package io.github.xinghe98.skein.ui.screens

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.input.TextFieldLineLimits
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.CallMade
import androidx.compose.material.icons.automirrored.outlined.CompareArrows
import androidx.compose.material.icons.automirrored.outlined.FormatListBulleted
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.automirrored.outlined.PlaylistAdd
import androidx.compose.material.icons.filled.PushPin
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.FolderOpen
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.GppGood
import androidx.compose.material.icons.outlined.GppMaybe
import androidx.compose.material.icons.outlined.Groups
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.TableChart
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material3.BottomSheetDefaults
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableLongState
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.listSaver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.LocalPresenterRules
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.i18n.LocalSkeinLocale
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.i18n.skeinString
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.platform.currentEpochMillis
import io.github.xinghe98.skein.platform.isImageContextAttachment
import io.github.xinghe98.skein.platform.mergeComposerUploadedAttachmentsWithOrdinals
import io.github.xinghe98.skein.platform.partitionUserBubbleAttachments
import io.github.xinghe98.skein.platform.platformImagePasteReceiver
import io.github.xinghe98.skein.platform.rememberPlatformAttachmentPicker
import io.github.xinghe98.skein.platform.rememberPlatformClipboard
import io.github.xinghe98.skein.platform.rememberPlatformFileSharer
import io.github.xinghe98.skein.protocol.ActiveSubagentItem
import io.github.xinghe98.skein.protocol.ActivitySummary
import io.github.xinghe98.skein.protocol.ActivitySummaryFallback
import io.github.xinghe98.skein.protocol.ApprovalRequest
import io.github.xinghe98.skein.protocol.ContextAttachment
import io.github.xinghe98.skein.protocol.ContextUsageLevel
import io.github.xinghe98.skein.protocol.ContextWindowFallback
import io.github.xinghe98.skein.protocol.ContextWindowUsage
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.DiffUpdatedPayload
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.InlineAnnotation
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.protocol.ModelRoleRules
import io.github.xinghe98.skein.protocol.OptimisticMessage
import io.github.xinghe98.skein.protocol.OutlineHeadingDto
import io.github.xinghe98.skein.protocol.PeerMessage
import io.github.xinghe98.skein.protocol.PeerPresence
import io.github.xinghe98.skein.protocol.PromptHistoryNavigator
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.collectSessionPromptHistory
import io.github.xinghe98.skein.protocol.ResolvedModelRole
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionErrorPayload
import io.github.xinghe98.skein.protocol.SessionTimeline
import io.github.xinghe98.skein.protocol.SubagentCollab
import io.github.xinghe98.skein.protocol.SubagentRunMeta
import io.github.xinghe98.skein.protocol.ThoughtBlock
import io.github.xinghe98.skein.protocol.TimelineLiveStatusFallback
import io.github.xinghe98.skein.protocol.TimelineLiveStatusInput
import io.github.xinghe98.skein.protocol.TimelineMessage
import io.github.xinghe98.skein.protocol.ToolCallState
import io.github.xinghe98.skein.protocol.TurnMetrics
import io.github.xinghe98.skein.protocol.TurnMetricsFallback
import io.github.xinghe98.skein.protocol.WorkLogPayload
import io.github.xinghe98.skein.protocol.WorktreeInfo
import io.github.xinghe98.skein.protocol.hasBackgroundActivity
import io.github.xinghe98.skein.protocol.hasComposerDraftContent
import io.github.xinghe98.skein.protocol.isSessionEffectivelyRunning
import io.github.xinghe98.skein.protocol.resolveActiveSubagentsForParent
import io.github.xinghe98.skein.protocol.resolveActiveBackgroundToolMap
import io.github.xinghe98.skein.protocol.resolveBackgroundWaitingDispatchedIds
import io.github.xinghe98.skein.state.DraftSessionState
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.state.SkeinUiActions
import io.github.xinghe98.skein.state.SkeinUiState
import io.github.xinghe98.skein.ui.components.AccessAndPlanSheet
import io.github.xinghe98.skein.ui.components.CalmBackgroundPresenceRing
import io.github.xinghe98.skein.ui.components.ActivitySummaryCard
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.AutocompleteTrigger
import io.github.xinghe98.skein.ui.components.BoundedLruCache
import io.github.xinghe98.skein.ui.components.BrandLogo
import io.github.xinghe98.skein.ui.components.ComposerAttachSheet
import io.github.xinghe98.skein.ui.components.ComposerAutocompleteTray
import io.github.xinghe98.skein.ui.components.ComposerContextDetailStrip
import io.github.xinghe98.skein.ui.components.ComposerTopMetaRow
import io.github.xinghe98.skein.ui.components.CrossSessionApprovalPeekChip
import io.github.xinghe98.skein.ui.components.DiffStatsText
import io.github.xinghe98.skein.ui.components.LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS
import io.github.xinghe98.skein.ui.components.LocalSkeinWindowHeightDp
import io.github.xinghe98.skein.ui.components.MASCOT_COMPACT_WINDOW_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_EMPTY_MIN_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MASCOT_TIMELINE_HEIGHT_DP
import io.github.xinghe98.skein.ui.components.MascotStartingButtonSize
import io.github.xinghe98.skein.ui.components.MascotStartingChipSize
import io.github.xinghe98.skein.ui.components.MascotStartingStageCompactSize
import io.github.xinghe98.skein.ui.components.MascotStartingStageSize
import io.github.xinghe98.skein.ui.components.MascotWorkingLoadingIndicator
import io.github.xinghe98.skein.ui.components.MarkdownLinkContext
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.MarkdownSegmentedDocument
import io.github.xinghe98.skein.ui.components.MarkdownSliceContent
import io.github.xinghe98.skein.ui.components.MarkdownText
import io.github.xinghe98.skein.ui.components.MarkdownVirtualSlice
import io.github.xinghe98.skein.ui.components.computeHeadingAnchorSlug
import io.github.xinghe98.skein.ui.components.buildPreviewSegmentedDocument
import io.github.xinghe98.skein.ui.components.segmentMarkdownForTimeline
import io.github.xinghe98.skein.ui.components.MentionAttachmentPill
import io.github.xinghe98.skein.ui.components.MentionLookup
import io.github.xinghe98.skein.ui.components.MentionSpanKind
import io.github.xinghe98.skein.ui.components.StableMentionHighlightOutputTransformation
import io.github.xinghe98.skein.ui.components.ModelEffortHarnessSheet
import io.github.xinghe98.skein.ui.components.ParsedFileLink
import io.github.xinghe98.skein.ui.components.PeerCard
import io.github.xinghe98.skein.ui.components.PeerReplyContext
import io.github.xinghe98.skein.ui.components.PeerTurnTrigger
import io.github.xinghe98.skein.ui.components.QuestionDraftState
import io.github.xinghe98.skein.ui.components.SKEIN_PILL_TINT_ALPHA
import io.github.xinghe98.skein.ui.components.SessionErrorTrayCard
import io.github.xinghe98.skein.ui.components.SkeinBackButton
import io.github.xinghe98.skein.ui.components.SkeinBottomGradientScrim
import io.github.xinghe98.skein.ui.components.SkeinCompactSurface
import io.github.xinghe98.skein.ui.components.SkeinEmptyState
import io.github.xinghe98.skein.ui.components.SkeinExpandedCollapseFooter
import io.github.xinghe98.skein.ui.components.SkeinHarnessTile
import io.github.xinghe98.skein.ui.components.SkeinMascot
import io.github.xinghe98.skein.ui.components.SkeinMascotImage
import io.github.xinghe98.skein.ui.components.SkeinPill
import io.github.xinghe98.skein.ui.components.SkeinSegmentedGap
import io.github.xinghe98.skein.ui.components.SkeinSegmentedRow
import io.github.xinghe98.skein.ui.components.SkeinSlidingPillBar
import io.github.xinghe98.skein.ui.components.SkeinTonalCircleButton
import io.github.xinghe98.skein.ui.components.TelescopingTraysStack
import io.github.xinghe98.skein.ui.components.TimelineLiveStatusBar
import io.github.xinghe98.skein.ui.components.TurnMetricsFooter
import io.github.xinghe98.skein.ui.components.UserBubbleImageAttachmentStrip
import io.github.xinghe98.skein.ui.components.WhereWorktreeSheet
import io.github.xinghe98.skein.ui.components.buildComposerMentionLookup
import io.github.xinghe98.skein.ui.components.extractWorkspaceDirectories
import io.github.xinghe98.skein.ui.components.imageAttachmentOrdinal
import io.github.xinghe98.skein.ui.components.imageAttachmentOrdinals
import io.github.xinghe98.skein.ui.components.insertImageMentionsAtSelection
import io.github.xinghe98.skein.ui.components.isMentionDirPath
import io.github.xinghe98.skein.ui.components.mentionPathDisplayBase
import io.github.xinghe98.skein.ui.components.removeImageMentionAndRenumber
import io.github.xinghe98.skein.ui.components.buildSearchHighlightedText
import io.github.xinghe98.skein.ui.components.buildUserBubbleAnnotatedText
import io.github.xinghe98.skein.ui.components.collectRecentPreviewArtifactPaths
import io.github.xinghe98.skein.ui.components.contextUsageFillColor
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.components.drawComposerTopEdgeContextBar
import io.github.xinghe98.skein.ui.components.drawPeerLandingBead
import io.github.xinghe98.skein.ui.components.enrichTriggerFromPeerMessage
import io.github.xinghe98.skein.ui.components.extractFileMentions
import io.github.xinghe98.skein.ui.components.extractSearchSnippet
import io.github.xinghe98.skein.ui.components.fileExtensionLower
import io.github.xinghe98.skein.ui.components.findMentionSpans
import io.github.xinghe98.skein.ui.components.formatFileMentionToken
import io.github.xinghe98.skein.ui.components.formatFileSizeBytes
import io.github.xinghe98.skein.ui.components.formatPeerTriggerTag
import io.github.xinghe98.skein.ui.components.guessMimeTypeForPath
import io.github.xinghe98.skein.ui.components.harnessShortName
import io.github.xinghe98.skein.ui.components.indexPeerRepliesByParentId
import io.github.xinghe98.skein.ui.components.isAgentArtifactSubpath
import io.github.xinghe98.skein.ui.components.isDocumentPreviewExtension
import io.github.xinghe98.skein.ui.components.isLikelyPeerTurnPrompt
import io.github.xinghe98.skein.ui.components.isMentionPrefixBoundary
import io.github.xinghe98.skein.ui.components.isOfficeDeliverableExtension
import io.github.xinghe98.skein.ui.components.isPreviewableArtifactExtension
import io.github.xinghe98.skein.ui.components.isRoleMentionSuffixBoundary
import io.github.xinghe98.skein.ui.components.localizedEffortLabel
import io.github.xinghe98.skein.ui.components.parsePeerTurnPrompt
import io.github.xinghe98.skein.ui.components.peerKindTint
import io.github.xinghe98.skein.ui.components.resolveAutocompleteCursor
import io.github.xinghe98.skein.ui.components.resolveHarnessBrand
import io.github.xinghe98.skein.ui.components.resolveModelBrand
import io.github.xinghe98.skein.ui.components.resolvePeerCoupling
import io.github.xinghe98.skein.ui.components.resolvePeerReplyContext
import io.github.xinghe98.skein.ui.components.shouldShowMascot
import io.github.xinghe98.skein.ui.components.skeinDisabledGrayscale
import io.github.xinghe98.skein.ui.components.skeinInsetGroupBorder
import io.github.xinghe98.skein.ui.components.skeinPrimaryButtonColors
import io.github.xinghe98.skein.ui.components.skeinSegmentShape
import io.github.xinghe98.skein.ui.components.synthesizePeerMessageFromTrigger
import io.github.xinghe98.skein.ui.screens.review.ArtifactsPane
import io.github.xinghe98.skein.ui.screens.review.DiffReviewPane
import io.github.xinghe98.skein.ui.screens.review.EditablePlanPane
import io.github.xinghe98.skein.ui.screens.review.FilesTreePane
import io.github.xinghe98.skein.ui.screens.review.WorkspaceArtifactPreviewModal
import io.github.xinghe98.skein.ui.theme.ActivityCategoryLoader
import io.github.xinghe98.skein.ui.theme.BraidedThinkingIndicator
import io.github.xinghe98.skein.ui.theme.GentleEllipsisIndicator
import io.github.xinghe98.skein.ui.theme.LocalSkeinAnimationsActive
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
import io.github.xinghe98.skein.ui.theme.SkeinMotion
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinThemeProvider
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.Space1
import io.github.xinghe98.skein.ui.theme.Space2
import io.github.xinghe98.skein.ui.theme.Space3
import io.github.xinghe98.skein.ui.theme.Space4
import io.github.xinghe98.skein.ui.theme.SpaceTight
import io.github.xinghe98.skein.ui.theme.glyphStrokeWeight
import io.github.xinghe98.skein.ui.theme.peerRelayStitchColor
import io.github.xinghe98.skein.ui.theme.rememberReducedMotion
import io.github.xinghe98.skein.ui.theme.skeinPressScale
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import org.jetbrains.compose.ui.tooling.preview.Preview
import kotlin.math.abs

// -----------------------------------------------------------------------------
// Pure Interleaved Timeline Model & Builder (Desktop 4-Invariant Parity)
// -----------------------------------------------------------------------------

internal sealed class AssistantHeaderVisual {
    data object Brand : AssistantHeaderVisual()
    data object BraidedThinking : AssistantHeaderVisual()
    data class ActiveActivity(
        val category: String,
        val kind: String,
        val name: String,
    ) : AssistantHeaderVisual()
}

internal fun resolveAssistantHeaderVisual(
    block: TimelineDisplayItem.AssistantTurnBlock,
): AssistantHeaderVisual {
    val activeActivity = block.activitySummary.items.lastOrNull { it.active }
    if (activeActivity != null) {
        return AssistantHeaderVisual.ActiveActivity(
            category = activeActivity.category,
            kind = activeActivity.kind,
            name = activeActivity.name,
        )
    }
    val activeTool = block.activeToolCalls.lastOrNull()
    if (activeTool != null) {
        return AssistantHeaderVisual.ActiveActivity(
            category = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
            kind = activeTool.kind,
            name = activeTool.name,
        )
    }
    val anyThoughtStreaming = block.thoughts.any { !it.completed }
    val isLive = block.isStreaming || anyThoughtStreaming
    return if (isLive) AssistantHeaderVisual.BraidedThinking else AssistantHeaderVisual.Brand
}

internal sealed class TimelineDisplayItem {
    abstract val key: String

    data class UserTurnItem(
        override val key: String,
        val message: TimelineMessage,
    ) : TimelineDisplayItem()

    data class AssistantTurnBlock(
        override val key: String,
        val turnId: String,
        val harness: String,
        val message: TimelineMessage?,
        val thoughts: List<ThoughtBlock>,
        val toolCalls: List<ToolCallState>,
        val pinnedSubagents: List<WorkLogPayload>,
        val regularWorkLogs: List<WorkLogPayload>,
        val activitySummary: ActivitySummary = ActivitySummary(),
        val isStreaming: Boolean,
        val isSyntheticPlaceholder: Boolean,
        val thinkingStartedAtMs: Long = 0L,
        val showDiffSummary: Boolean,
        val diffFilesCount: Int,
        val diffAdditions: Int,
        val diffDeletions: Int,
        val turnMetrics: TurnMetrics? = null,
        val peerTrigger: PeerTurnTrigger? = null,
        val stopReason: String = "",
    ) : TimelineDisplayItem() {
        val activeToolCalls: List<ToolCallState>
            get() = toolCalls.filter { isToolCallActive(it.status) }

        val completedToolCalls: List<ToolCallState>
            get() = toolCalls.filterNot { isToolCallActive(it.status) }
    }

    data class SystemMessageItem(
        override val key: String,
        val message: TimelineMessage,
    ) : TimelineDisplayItem()

    data class PeerMessageItem(
        override val key: String,
        val peerMessage: PeerMessage,
        val wokeTurn: Boolean = false,
        val steeredTurn: Boolean = false,
        val replyToSender: String = "",
        val replyToSenderSessionId: String = "",
        val replyToPreview: String = "",
    ) : TimelineDisplayItem()

    data class OptimisticTurnItem(
        override val key: String,
        val optimistic: OptimisticMessage,
    ) : TimelineDisplayItem()

    data class SessionErrorItem(
        override val key: String,
        val payload: SessionErrorPayload,
    ) : TimelineDisplayItem()

    fun withKey(newKey: String): TimelineDisplayItem =
        when (this) {
            is UserTurnItem -> copy(key = newKey)
            is AssistantTurnBlock -> copy(key = newKey)
            is SystemMessageItem -> copy(key = newKey)
            is PeerMessageItem -> copy(key = newKey)
            is OptimisticTurnItem -> copy(key = newKey)
            is SessionErrorItem -> copy(key = newKey)
        }
}

internal fun timelineDisplayItemContentType(item: TimelineDisplayItem): String =
    when (item) {
        is TimelineDisplayItem.UserTurnItem -> "user_turn"
        is TimelineDisplayItem.AssistantTurnBlock -> "assistant_turn"
        is TimelineDisplayItem.SystemMessageItem -> "system_turn"
        is TimelineDisplayItem.PeerMessageItem -> "peer_message"
        is TimelineDisplayItem.OptimisticTurnItem -> "optimistic_turn"
        is TimelineDisplayItem.SessionErrorItem -> "session_error"
    }

internal fun ensureUniqueTimelineDisplayKeys(items: List<TimelineDisplayItem>): List<TimelineDisplayItem> {
    if (items.isEmpty()) return items
    val used = HashSet<String>(items.size + 6)
    used.add(TIMELINE_BOTTOM_ANCHOR_KEY)
    used.add("empty-timeline")
    used.add("hydrating-timeline")
    used.add("hydrating-older-history")
    used.add("legacy-empty")
    val dupCounts = HashMap<String, Int>()
    var anyRewritten = false
    val out = ArrayList<TimelineDisplayItem>(items.size)
    items.forEachIndexed { index, item ->
        val rawKey = item.key.trim().ifEmpty { "tl-item-$index" }
        val uniqueKey = if (rawKey == item.key && used.add(rawKey)) {
            rawKey
        } else {
            anyRewritten = true
            if (used.add(rawKey)) {
                rawKey
            } else {
                var nextDup = (dupCounts[rawKey] ?: 0) + 1
                var candidate = "$rawKey#dup$nextDup"
                while (!used.add(candidate)) {
                    nextDup++
                    candidate = "$rawKey#dup$nextDup"
                }
                dupCounts[rawKey] = nextDup
                candidate
            }
        }
        out.add(if (uniqueKey == item.key) item else item.withKey(uniqueKey))
    }
    return if (anyRewritten) out else items
}

internal fun replaceAutocompleteToken(
    composerText: String,
    activeTrigger: AutocompleteTrigger,
    replacement: String,
): String? {
    if (activeTrigger.kind == AutocompleteKind.NONE) return null
    val safeStart = activeTrigger.tokenStart.coerceIn(0, composerText.length)
    val safeEnd = activeTrigger.tokenEnd.coerceIn(safeStart, composerText.length)
    val before = composerText.substring(0, safeStart)
    val after = composerText.substring(safeEnd)
    return "$before$replacement$after"
}

internal fun replaceAutocompleteTokenValue(
    value: TextFieldValue,
    activeTrigger: AutocompleteTrigger,
    replacement: String,
): TextFieldValue? {
    if (activeTrigger.kind == AutocompleteKind.NONE) return null
    val text = value.text
    val safeStart = activeTrigger.tokenStart.coerceIn(0, text.length)
    val safeEnd = activeTrigger.tokenEnd.coerceIn(safeStart, text.length)
    val before = text.substring(0, safeStart)
    val after = text.substring(safeEnd)
    val nextText = "$before$replacement$after"
    val nextCursor = (safeStart + replacement.length).coerceIn(0, nextText.length)
    return TextFieldValue(
        text = nextText,
        selection = TextRange(nextCursor),
        composition = null,
    )
}

/**
 * Synchronously replaces the active `@` or `/` autocomplete token directly in [textFieldState]
 * and returns the resulting [TextFieldValue] with cleared IME composition.
 *
 * Re-detecting against the live [TextFieldState] buffer (mirroring desktop
 * `acceptComposerAutocomplete`) prevents iOS IME marked-text commits or async `LaunchedEffect`
 * hops from clobbering `@role`, `@file`, `@session`, or `/command` completions.
 */
internal fun applyAutocompleteSelectionToTextFieldState(
    textFieldState: TextFieldState,
    fallbackValue: TextFieldValue,
    fallbackTrigger: AutocompleteTrigger,
    replacement: String,
): TextFieldValue? {
    val liveText = textFieldState.text.toString()
    val liveValue = TextFieldValue(
        text = liveText,
        selection = textFieldState.selection,
        composition = textFieldState.composition,
    )
    val liveCursor = resolveAutocompleteCursor(liveValue)
    val liveTrigger = detectAutocompleteTrigger(liveValue.text, liveCursor, liveValue.composition)
    val (targetValue, effectiveTrigger) = when {
        liveTrigger.kind != AutocompleteKind.NONE -> liveValue to liveTrigger
        fallbackTrigger.kind != AutocompleteKind.NONE &&
            liveText == fallbackValue.text -> liveValue to fallbackTrigger
        fallbackTrigger.kind != AutocompleteKind.NONE -> fallbackValue to fallbackTrigger
        else -> return null
    }
    val nextValue = replaceAutocompleteTokenValue(
        value = targetValue,
        activeTrigger = effectiveTrigger,
        replacement = replacement,
    ) ?: return null
    textFieldState.edit {
        if (asCharSequence().toString() == targetValue.text) {
            val safeStart = effectiveTrigger.tokenStart.coerceIn(0, length)
            val safeEnd = effectiveTrigger.tokenEnd.coerceIn(safeStart, length)
            replace(safeStart, safeEnd, replacement)
        } else {
            replace(0, length, nextValue.text)
        }
        selection = TextRange(
            nextValue.selection.start.coerceIn(0, length),
            nextValue.selection.end.coerceIn(0, length),
        )
    }
    return nextValue
}

internal fun insertAtMentionTokenValue(value: TextFieldValue): TextFieldValue {
    val text = value.text
    val safeStart = minOf(value.selection.start, value.selection.end).coerceIn(0, text.length)
    val safeEnd = maxOf(value.selection.start, value.selection.end).coerceIn(safeStart, text.length)
    val before = text.substring(0, safeStart)
    val after = text.substring(safeEnd)
    val needsLeadingSpace = before.isNotEmpty() && !before.last().isWhitespace()
    val insertion = if (needsLeadingSpace) " @" else "@"
    val nextText = "$before$insertion$after"
    val nextCursor = (safeStart + insertion.length).coerceIn(0, nextText.length)
    return TextFieldValue(
        text = nextText,
        selection = TextRange(nextCursor),
        composition = null,
    )
}

internal fun insertSlashCommandTokenValue(value: TextFieldValue): TextFieldValue {
    val text = value.text
    if (text.startsWith("/")) return value
    val nextText = "/$text"
    val nextCursor = if (text.isEmpty()) {
        1
    } else {
        (maxOf(value.selection.start, value.selection.end) + 1).coerceIn(1, nextText.length)
    }
    return TextFieldValue(
        text = nextText,
        selection = TextRange(nextCursor),
        composition = null,
    )
}

internal fun isToolCallActive(status: String): Boolean =
    when (status.trim().lowercase()) {
        "", "running", "pending", "in_progress" -> true
        else -> false
    }

private data class IndexedTimelineEntry(
    val item: TimelineDisplayItem,
    val seq: Long,
    val tsMs: Long,
)

private class TurnSeqBucket<T>(
    private val seqOf: (T) -> Long,
) {
    private val items = ArrayList<T>()
    private var consumed: BooleanArray = BooleanArray(0)
    private var start: Int = 0

    fun add(item: T) {
        items.add(item)
    }

    fun hasRemaining(): Boolean = start < items.size

    fun drain(maxSeq: Long, takeAll: Boolean): List<T> {
        if (start >= items.size) return emptyList()
        if (consumed.size < items.size) {
            consumed = consumed.copyOf(items.size)
        }
        val out = ArrayList<T>()
        if (takeAll || maxSeq <= 0L) {
            for (i in start until items.size) {
                if (consumed[i]) continue
                consumed[i] = true
                out.add(items[i])
            }
            start = items.size
            return out
        }
        for (i in start until items.size) {
            if (consumed[i]) continue
            val seq = seqOf(items[i])
            if (seq <= 0L || seq <= maxSeq) {
                consumed[i] = true
                out.add(items[i])
            }
        }
        while (start < items.size && consumed[start]) {
            start++
        }
        return out
    }

    fun hasRemainingAfter(cutoffSeq: Long, pred: (T) -> Boolean): Boolean {
        if (start >= items.size) return false
        for (i in start until items.size) {
            if (i < consumed.size && consumed[i]) continue
            if (seqOf(items[i]) > cutoffSeq && pred(items[i])) {
                return true
            }
        }
        return false
    }
}

private fun hasStreamingAssistantForTurn(items: List<TimelineDisplayItem>, rawTurnId: String): Boolean {
    val tid = rawTurnId.trim()
    for (item in items) {
        if (item !is TimelineDisplayItem.AssistantTurnBlock || !item.isStreaming) continue
        if (tid.isEmpty() || item.turnId.trim() == tid) return true
    }
    return false
}

private fun clearLiveTurnMetricsForTurn(items: MutableList<TimelineDisplayItem>, rawTurnId: String) {
    val tid = rawTurnId.trim()
    if (tid.isEmpty()) return
    for (i in items.indices) {
        val blk = items[i] as? TimelineDisplayItem.AssistantTurnBlock ?: continue
        if (blk.turnId.trim() == tid && blk.turnMetrics?.isLive == true) {
            items[i] = blk.copy(turnMetrics = null)
        }
    }
}

private fun parseTimelineTimestampMs(raw: String): Long {
    if (raw.isBlank()) return 0L
    return IsoTimeParser.parseEpochMillis(raw) ?: 0L
}

/**
 * Formats thinking elapsed duration with desktop parity (`timeline_thinking.go:formatThinkingElapsed`):
 * `< 10s` -> one decimal (`2.4s`), `10s..59s` -> whole seconds (`14s`), `>= 60s` -> `1m 12s` / `2m`.
 */
internal fun formatThinkingElapsed(elapsedMs: Long): String {
    val clampedMs = elapsedMs.coerceAtLeast(100L)
    if (clampedMs < 10_000L) {
        return "${IsoTimeParser.formatOneDecimal(clampedMs / 1000.0)}s"
    }
    val totalSec = (clampedMs + 500L) / 1000L
    if (totalSec < 60L) {
        return "${totalSec}s"
    }
    val mins = totalSec / 60L
    val remSec = totalSec % 60L
    return if (remSec == 0L) "${mins}m" else "${mins}m ${remSec}s"
}

private fun peerBeforeNormal(pSeq: Long, pTsMs: Long, nSeq: Long, nTsMs: Long): Boolean {
    if (pTsMs > 0L && nTsMs > 0L && pTsMs != nTsMs) {
        return pTsMs < nTsMs
    }
    if (pSeq > 0L && nSeq > 0L && pSeq != nSeq) {
        return pSeq < nSeq
    }
    return false
}

private fun peerEntryBeforeNormalEntry(p: IndexedTimelineEntry, n: IndexedTimelineEntry): Boolean {
    if (p.tsMs > 0L && n.tsMs > 0L && p.tsMs != n.tsMs) {
        return p.tsMs < n.tsMs
    }
    if (p.seq > 0L && n.seq > 0L && p.seq != n.seq) {
        return p.seq < n.seq
    }
    val peerItem = p.item as? TimelineDisplayItem.PeerMessageItem
    if (peerItem != null && (peerItem.wokeTurn || peerItem.steeredTurn) && n.item is TimelineDisplayItem.AssistantTurnBlock) {
        return true
    }
    return false
}

private fun orderIndexedTimelineEntries(entries: List<IndexedTimelineEntry>): List<IndexedTimelineEntry> {
    if (entries.size <= 1) return entries
    val allSeq = entries.all { it.seq > 0L }
    val allTs = entries.all { it.tsMs > 0L }
    return when {
        allTs -> entries.withIndex()
            .sortedWith(
                compareBy<IndexedValue<IndexedTimelineEntry>> { it.value.tsMs }
                    .thenBy { if (it.value.seq > 0L) it.value.seq else Long.MAX_VALUE }
                    .thenBy { it.index },
            )
            .map { it.value }
        allSeq -> entries.withIndex()
            .sortedWith(compareBy<IndexedValue<IndexedTimelineEntry>> { it.value.seq }.thenBy { it.index })
            .map { it.value }
        else -> entries
    }
}

private fun mergeOrderedTimelineEntries(
    a: List<IndexedTimelineEntry>,
    b: List<IndexedTimelineEntry>,
): List<IndexedTimelineEntry> {
    if (b.isEmpty()) return a
    if (a.isEmpty()) return b
    val out = ArrayList<IndexedTimelineEntry>(a.size + b.size)
    var ai = 0
    var bi = 0
    while (ai < a.size && bi < b.size) {
        if (peerBeforeNormal(b[bi].seq, b[bi].tsMs, a[ai].seq, a[ai].tsMs)) {
            out.add(b[bi++])
        } else {
            out.add(a[ai++])
        }
    }
    while (ai < a.size) out.add(a[ai++])
    while (bi < b.size) out.add(b[bi++])
    return out
}

/**
 * Pure, deterministic multi-turn interleaved timeline projection enforcing all 4 desktop invariants:
 * 1. Multi-turn interleaving by `turnId` & `seq` (`User` -> `AssistantTurnBlock` per turn).
 * 2. Turn 2+ synthetic streaming placeholder when thoughts/toolCalls/workLog arrive after a user turn
 *    before the assistant's first `message.delta`, never attaching back onto a prior turn.
 * 3. Subagent (`kind == "subagent"`) worklogs and active tool calls stay surfaced even when tools fold.
 * 4. `PeerMessage` entries interleave chronologically / by `deliveredSeq` via two-pointer merge,
 *    suppressing duplicate raw `<skein_peer_message>` / `[skein peer overlap]` user bubbles and
 *    attaching peer trigger provenance onto peer-woken assistant turns.
 */
internal fun buildInterleavedTimelineItems(
    timeline: SessionTimeline,
    sessionHarness: String,
    diff: DiffUpdatedPayload? = null,
    isSessionRunning: Boolean = false,
    peerPresences: Map<String, PeerPresence> = emptyMap(),
    sessions: List<Session> = emptyList(),
    peerFallbackLabel: String = "",
    isGitProject: Boolean = true,
): List<TimelineDisplayItem> {
    val rawOrderedMessages = if (timeline.messages.isNotEmpty() && timeline.messages.all { it.seq > 0L }) {
        timeline.messages.withIndex()
            .sortedWith(compareBy<IndexedValue<TimelineMessage>> { it.value.seq }.thenBy { it.index })
            .map { it.value }
    } else {
        timeline.messages
    }

    val orderedThoughts = if (timeline.thoughts.isNotEmpty() && timeline.thoughts.all { it.seq > 0L }) {
        timeline.thoughts.withIndex()
            .sortedWith(compareBy<IndexedValue<ThoughtBlock>> { it.value.seq }.thenBy { it.index })
            .map { it.value }
    } else {
        timeline.thoughts
    }

    val orderedTools = if (timeline.toolCalls.isNotEmpty() && timeline.toolCalls.all { it.seq > 0L }) {
        timeline.toolCalls.withIndex()
            .sortedWith(compareBy<IndexedValue<ToolCallState>> { it.value.seq }.thenBy { it.index })
            .map { it.value }
    } else {
        timeline.toolCalls
    }

    val thoughtsByTurn = LinkedHashMap<String, TurnSeqBucket<ThoughtBlock>>()
    val unkeyedThoughts = mutableListOf<ThoughtBlock>()
    orderedThoughts.forEach { tb ->
        val tid = tb.turnId.trim()
        if (tid.isNotEmpty()) {
            thoughtsByTurn.getOrPut(tid) { TurnSeqBucket { it.seq } }.add(tb)
        } else {
            unkeyedThoughts.add(tb)
        }
    }

    val toolsByTurn = LinkedHashMap<String, TurnSeqBucket<ToolCallState>>()
    val toolTurnById = HashMap<String, String>(orderedTools.size)
    val toolSeqById = HashMap<String, Long>(orderedTools.size)
    val unkeyedTools = mutableListOf<ToolCallState>()
    orderedTools.forEach { tc ->
        val tcId = tc.toolCallId.trim()
        val tid = tc.turnId.trim()
        if (tcId.isNotEmpty()) {
            if (tc.seq > 0L) {
                toolSeqById[tcId] = tc.seq
            }
            if (tid.isNotEmpty()) {
                toolTurnById[tcId] = tid
            }
        }
        if (tid.isNotEmpty()) {
            toolsByTurn.getOrPut(tid) { TurnSeqBucket { it.seq } }.add(tc)
        } else {
            unkeyedTools.add(tc)
        }
    }

    fun workLogEffectiveSeq(wl: WorkLogPayload): Long {
        if (wl.seq > 0L) return wl.seq
        val id = wl.entryId.trim()
        return if (id.isNotEmpty()) toolSeqById[id] ?: 0L else 0L
    }

    val workLogsByTurn = LinkedHashMap<String, TurnSeqBucket<WorkLogPayload>>()
    val unkeyedWorkLogs = mutableListOf<WorkLogPayload>()
    timeline.workLog.forEach { wl ->
        val tid = wl.turnId.trim().ifEmpty {
            wl.entryId.trim().takeIf { it.isNotEmpty() }?.let { toolTurnById[it] }.orEmpty()
        }
        if (tid.isNotEmpty()) {
            workLogsByTurn.getOrPut(tid) { TurnSeqBucket(::workLogEffectiveSeq) }.add(wl)
        } else {
            unkeyedWorkLogs.add(wl)
        }
    }

    val harnessByTurn = mutableMapOf<String, String>()
    val turnHasNonFillerAssistant = HashSet<String>()
    val turnHasSteer = HashSet<String>()
    rawOrderedMessages.forEach { msg ->
        val tid = msg.turnId.trim()
        if (tid.isEmpty()) return@forEach
        if (msg.harness.isNotBlank()) {
            harnessByTurn[tid] = msg.harness
        }
        when (msg.role) {
            ProtocolConstants.ROLE_USER -> {
                if (msg.steered) {
                    turnHasSteer.add(tid)
                }
            }
            ProtocolConstants.ROLE_ASSISTANT -> {
                if (msg.attachments.isNotEmpty() ||
                    msg.annotations.isNotEmpty() ||
                    !LocalPresenterRules.isDegenerateToolFillerText(msg.content)
                ) {
                    turnHasNonFillerAssistant.add(tid)
                }
            }
        }
    }

    fun isTurnCompleted(rawTurnId: String): Boolean {
        val tid = rawTurnId.trim()
        return tid.isNotEmpty() && timeline.turns[tid]?.completed == true
    }

    // Filter out degenerate filler assistant messages (e.g. standalone "." or "\n"
    // emitted before tool calls by kimi/deepseek/grok gateways) before lookahead
    // scanning so their thoughts and tools fold into unified activity cards rather
    // than fragmenting into repeated "." cards with export chips.
    val orderedMessages = if (rawOrderedMessages.isEmpty()) {
        rawOrderedMessages
    } else {
        rawOrderedMessages.filterNot { msg ->
            val tid = msg.turnId.trim()
            val turnHasToolsOrWL = (tid.isNotEmpty() && (toolsByTurn.containsKey(tid) || workLogsByTurn.containsKey(tid))) ||
                (tid.isEmpty() && (unkeyedTools.isNotEmpty() || unkeyedWorkLogs.isNotEmpty()))
            val turnHasThoughts = (tid.isNotEmpty() && thoughtsByTurn.containsKey(tid)) ||
                (tid.isEmpty() && unkeyedThoughts.isNotEmpty())
            val isTurnRunning = tid.isNotEmpty() && isSessionRunning && !isTurnCompleted(tid)
            LocalPresenterRules.isTransparentFillerAssistantMessage(
                msg = msg,
                turnHasToolOrWorkLog = turnHasToolsOrWL,
                turnHasThought = turnHasThoughts,
                turnHasNonFillerAssistant = tid.isNotEmpty() && tid in turnHasNonFillerAssistant,
                turnHasSteer = tid.isNotEmpty() && tid in turnHasSteer,
                isTurnRunning = isTurnRunning,
            )
        }
    }

    // Pre-scan per-message lookahead inside each turnId so completed assistant
    // segments never swallow thoughts/tools/worklogs occurring after a steer
    // barrier or belonging to a later assistant segment.
    val nextSteerSeqAfter = LongArray(orderedMessages.size)
    val hasLaterAssistantInTurn = BooleanArray(orderedMessages.size)
    val seenSteerSeqByTurn = HashMap<String, Long>()
    val seenAsstByTurn = HashSet<String>()
    for (i in orderedMessages.lastIndex downTo 0) {
        val m = orderedMessages[i]
        val tid = m.turnId.trim()
        if (tid.isEmpty()) continue
        nextSteerSeqAfter[i] = seenSteerSeqByTurn[tid] ?: 0L
        hasLaterAssistantInTurn[i] = tid in seenAsstByTurn
        when (m.role) {
            ProtocolConstants.ROLE_USER -> {
                if (m.steered && m.seq > 0L) {
                    seenSteerSeqByTurn[tid] = m.seq
                }
            }
            ProtocolConstants.ROLE_ASSISTANT -> {
                seenAsstByTurn.add(tid)
            }
        }
    }

    data class PendingPeerWakeState(
        val turnId: String,
        val keySeed: String,
        val harness: String,
        val timestampMs: Long,
        val trigger: PeerTurnTrigger,
    )

    val knownPeerById = LinkedHashMap<String, PeerMessage>(timeline.peerMessages.size)
    timeline.peerMessages.forEach { pm ->
        val id = pm.id.trim()
        if (id.isNotEmpty()) {
            knownPeerById[id] = pm
        }
    }
    val peerTriggerByTurn = mutableMapOf<String, PeerTurnTrigger>()
    val wokePeerIds = mutableSetOf<String>()
    val steeredPeerIds = mutableSetOf<String>()
    val triggerSeqByPeerId = mutableMapOf<String, Long>()
    val triggerTsByPeerId = mutableMapOf<String, Long>()
    val syntheticPeerEntries = mutableListOf<IndexedTimelineEntry>()
    var pendingPeerWake: PendingPeerWakeState? = null

    val assistantTurnSeen = mutableSetOf<String>()
    val assistantSegmentCountByTurn: MutableMap<String, Int> = HashMap()
    val normalEntries = mutableListOf<IndexedTimelineEntry>()
    var lastAssistantIdx = -1
    var lastUserIdx = -1
    var lastUserTurnId = ""
    var lastActiveTurnId = ""
    var lastUserHarness = ""
    var lastUserSeq = 0L
    var lastUserTsMs = 0L
    var pendingUserTurnId = ""

    fun hasActiveRemainingAfter(rawTurnId: String, cutoffSeq: Long): Boolean {
        val tid = rawTurnId.trim()
        if (tid.isEmpty()) return false
        if (thoughtsByTurn[tid]?.hasRemainingAfter(cutoffSeq) { !it.completed } == true) return true
        if (toolsByTurn[tid]?.hasRemainingAfter(cutoffSeq) { isToolCallActive(it.status) } == true) return true
        if (workLogsByTurn[tid]?.hasRemainingAfter(cutoffSeq) { isToolCallActive(it.status) } == true) return true
        return false
    }

    fun nextAssistantTurnKey(rawTurnId: String, fallbackKey: String): String {
        val tid = rawTurnId.trim()
        if (tid.isEmpty()) return fallbackKey
        val segIdx = assistantSegmentCountByTurn[tid] ?: 0
        assistantSegmentCountByTurn[tid] = segIdx + 1
        return if (segIdx == 0) {
            "asst-turn-${timeline.sessionId}-$tid"
        } else {
            "asst-turn-${timeline.sessionId}-$tid-seg-$segIdx"
        }
    }

    fun emitSyntheticAssistantForTurn(
        rawTurnId: String,
        maxSeq: Long,
        takeAll: Boolean,
        settledByBarrier: Boolean,
    ) {
        val tid = rawTurnId.trim()
        if (tid.isEmpty()) return
        val turnThoughts = thoughtsByTurn[tid]?.drain(maxSeq, takeAll).orEmpty()
        val turnTools = toolsByTurn[tid]?.drain(maxSeq, takeAll).orEmpty()
        val turnWorkLogs = workLogsByTurn[tid]?.drain(maxSeq, takeAll).orEmpty()
        if (turnThoughts.isEmpty() && turnTools.isEmpty() && turnWorkLogs.isEmpty()) return

    val turnSubagents = turnWorkLogs.filter {
        it.kind.equals("subagent", ignoreCase = true) || it.subagent != null
    }
    val turnRegularLogs = turnWorkLogs.filterNot {
        it.kind.equals("subagent", ignoreCase = true) || it.subagent != null
    }
        val resolvedHarness = harnessByTurn[tid].orEmpty().ifBlank { sessionHarness }
        val streaming = turnThoughts.any { !it.completed } ||
            turnTools.any { isToolCallActive(it.status) } ||
            turnWorkLogs.any { isToolCallActive(it.status) } ||
            (!settledByBarrier && isSessionRunning && !isTurnCompleted(tid))

        var wlSeq = 0L
        for (wl in turnWorkLogs) {
            val s = workLogEffectiveSeq(wl)
            if (s > 0L && (wlSeq == 0L || s < wlSeq)) {
                wlSeq = s
            }
        }
        val seq = listOfNotNull(
            turnThoughts.firstOrNull { it.seq > 0L }?.seq,
            turnTools.firstOrNull { it.seq > 0L }?.seq,
            wlSeq.takeIf { it > 0L },
        ).minOrNull() ?: 0L
        val tsMs = listOfNotNull(
            turnThoughts.firstOrNull { parseTimelineTimestampMs(it.timestamp) > 0L }
                ?.let { parseTimelineTimestampMs(it.timestamp) },
            turnTools.firstOrNull { parseTimelineTimestampMs(it.timestamp) > 0L }
                ?.let { parseTimelineTimestampMs(it.timestamp) },
        ).minOrNull() ?: 0L

        assistantTurnSeen += tid
        val block = TimelineDisplayItem.AssistantTurnBlock(
            key = nextAssistantTurnKey(tid, "asst-pending-${timeline.sessionId}-$tid"),
            turnId = rawTurnId,
            harness = resolvedHarness,
            message = null,
            thoughts = turnThoughts,
            toolCalls = turnTools,
            pinnedSubagents = turnSubagents,
            regularWorkLogs = turnRegularLogs,
            isStreaming = streaming,
            isSyntheticPlaceholder = true,
            thinkingStartedAtMs = tsMs,
            showDiffSummary = false,
            diffFilesCount = 0,
            diffAdditions = 0,
            diffDeletions = 0,
            peerTrigger = peerTriggerByTurn[tid],
        )
        if (pendingPeerWake != null && (pendingPeerWake!!.turnId.isEmpty() || pendingPeerWake!!.turnId == tid)) {
            pendingPeerWake = null
        }
        lastAssistantIdx = normalEntries.size
        normalEntries.add(IndexedTimelineEntry(block, seq, tsMs))
    }

    orderedMessages.forEachIndexed { idx, msg ->
        val stableMsgKey = msg.id.trim().ifEmpty {
            if (msg.seq > 0L) "${timeline.sessionId}-seq-${msg.seq}" else "${timeline.sessionId}-$idx"
        }
        val msgTsMs = parseTimelineTimestampMs(msg.timestamp)
        when (msg.role) {
            ProtocolConstants.ROLE_USER -> {
                val tid = msg.turnId.trim()
                if (msg.steered) {
                    // Flush any thoughts/tools/worklogs that happened BEFORE this steer barrier
                    // so pre-steer activity stays above the steer bubble and post-steer activity
                    // renders live below it.
                    if (tid.isNotEmpty() && msg.seq > 0L) {
                        emitSyntheticAssistantForTurn(tid, maxSeq = msg.seq, takeAll = false, settledByBarrier = true)
                    }
                    if (tid.isNotEmpty()) {
                        lastActiveTurnId = tid
                    }
                } else {
                    // If the previous user turn had pending thoughts/tools without an assistant reply,
                    // flush its synthetic placeholder right before this new turn so turns never cross-wire.
                    val pendingTid = pendingUserTurnId.trim()
                    if (pendingTid.isNotEmpty() && pendingTid != tid) {
                        emitSyntheticAssistantForTurn(pendingUserTurnId, maxSeq = 0L, takeAll = true, settledByBarrier = true)
                    }
                    if (lastActiveTurnId.isNotEmpty() && lastActiveTurnId != tid && lastActiveTurnId != pendingTid) {
                        emitSyntheticAssistantForTurn(lastActiveTurnId, maxSeq = 0L, takeAll = true, settledByBarrier = true)
                    }
                    if (tid.isNotEmpty()) {
                        lastActiveTurnId = tid
                    }
                }
                val parsedTrigger = parsePeerTurnPrompt(msg.content, msg.steered)
                if (parsedTrigger != null) {
                    val peerId = parsedTrigger.messageId.trim()
                    val knownPeer = if (peerId.isNotEmpty()) knownPeerById[peerId] else null
                    val effectiveTrigger = if (knownPeer != null) {
                        enrichTriggerFromPeerMessage(parsedTrigger, knownPeer)
                    } else {
                        parsedTrigger
                    }

                    if (knownPeer != null) {
                        if (msg.steered) {
                            steeredPeerIds += peerId
                        } else if (!effectiveTrigger.overlapNotice) {
                            wokePeerIds += peerId
                        }
                        if (msg.seq > 0L && peerId !in triggerSeqByPeerId) {
                            triggerSeqByPeerId[peerId] = msg.seq
                        }
                        if (msgTsMs > 0L && peerId !in triggerTsByPeerId) {
                            triggerTsByPeerId[peerId] = msgTsMs
                        }
                    } else {
                        val synthPm = synthesizePeerMessageFromTrigger(timeline.sessionId, msg, effectiveTrigger)
                        val synthKey = if (msg.id.isBlank() && effectiveTrigger.messageId.isBlank()) {
                            "peer-${synthPm.id}-$idx"
                        } else {
                            "peer-${synthPm.id}"
                        }
                        syntheticPeerEntries.add(
                            IndexedTimelineEntry(
                                item = TimelineDisplayItem.PeerMessageItem(
                                    key = synthKey,
                                    peerMessage = synthPm,
                                    wokeTurn = !msg.steered && !effectiveTrigger.overlapNotice,
                                    steeredTurn = msg.steered,
                                ),
                                seq = msg.seq,
                                tsMs = msgTsMs,
                            ),
                        )
                    }

                    if (tid.isNotEmpty()) {
                        if (!effectiveTrigger.overlapNotice || tid !in peerTriggerByTurn) {
                            peerTriggerByTurn[tid] = effectiveTrigger
                        }
                    }
                    if (!msg.steered) {
                        pendingUserTurnId = msg.turnId
                        lastUserTurnId = msg.turnId
                        lastUserHarness = msg.harness
                        lastUserSeq = msg.seq
                        lastUserTsMs = msgTsMs
                        lastUserIdx = normalEntries.size
                        pendingPeerWake = PendingPeerWakeState(
                            turnId = tid,
                            keySeed = tid.ifEmpty { stableMsgKey },
                            harness = msg.harness,
                            timestampMs = msgTsMs,
                            trigger = effectiveTrigger,
                        )
                    }
                    return@forEachIndexed
                }

                if (!msg.steered) {
                    pendingUserTurnId = msg.turnId
                    lastUserTurnId = msg.turnId
                    lastUserHarness = msg.harness
                    lastUserSeq = msg.seq
                    lastUserTsMs = msgTsMs
                    pendingPeerWake = null
                }
                lastUserIdx = normalEntries.size
                normalEntries.add(
                    IndexedTimelineEntry(
                        item = TimelineDisplayItem.UserTurnItem(
                            key = "u-$stableMsgKey-${msg.seq}",
                            message = msg,
                        ),
                        seq = msg.seq,
                        tsMs = msgTsMs,
                    ),
                )
            }

            ProtocolConstants.ROLE_SYSTEM -> {
                normalEntries.add(
                    IndexedTimelineEntry(
                        item = TimelineDisplayItem.SystemMessageItem(
                            key = "sys-$stableMsgKey-${msg.seq}",
                            message = msg,
                        ),
                        seq = msg.seq,
                        tsMs = msgTsMs,
                    ),
                )
            }

            else -> {
                val turnId = msg.turnId
                val trimmedTurnId = turnId.trim()
                if (trimmedTurnId.isNotEmpty()) {
                    assistantTurnSeen += trimmedTurnId
                    lastActiveTurnId = trimmedTurnId
                }
                val effEndSeq = maxOf(msg.seq, msg.lastSeq)
                val cutoffSeq: Long
                val takeAll: Boolean
                if (msg.streaming) {
                    when {
                        nextSteerSeqAfter[idx] > 0L -> {
                            cutoffSeq = nextSteerSeqAfter[idx]
                            takeAll = false
                        }
                        hasLaterAssistantInTurn[idx] && effEndSeq > 0L -> {
                            cutoffSeq = effEndSeq
                            takeAll = false
                        }
                        else -> {
                            cutoffSeq = 0L
                            takeAll = true
                        }
                    }
                } else {
                    val hasProse = msg.content.isNotBlank()
                    val shouldSplit = effEndSeq > 0L && (
                        nextSteerSeqAfter[idx] > 0L ||
                            hasLaterAssistantInTurn[idx] ||
                            hasProse
                        )
                    if (shouldSplit) {
                        cutoffSeq = effEndSeq
                        takeAll = false
                    } else {
                        cutoffSeq = 0L
                        takeAll = true
                    }
                }

                val turnThoughts = if (trimmedTurnId.isNotEmpty()) {
                    thoughtsByTurn[trimmedTurnId]?.drain(cutoffSeq, takeAll).orEmpty()
                } else {
                    emptyList()
                }
                val turnTools = if (trimmedTurnId.isNotEmpty()) {
                    toolsByTurn[trimmedTurnId]?.drain(cutoffSeq, takeAll).orEmpty()
                } else {
                    emptyList()
                }
                val turnWorkLogs = if (trimmedTurnId.isNotEmpty()) {
                    workLogsByTurn[trimmedTurnId]?.drain(cutoffSeq, takeAll).orEmpty()
                } else {
                    emptyList()
                }
                val turnSubagents = turnWorkLogs.filter {
                    it.kind.equals("subagent", ignoreCase = true) || it.subagent != null
                }
                val turnRegularLogs = turnWorkLogs.filterNot {
                    it.kind.equals("subagent", ignoreCase = true) || it.subagent != null
                }
                if (trimmedTurnId.isNotEmpty() && pendingUserTurnId.trim() == trimmedTurnId) {
                    pendingUserTurnId = ""
                }
                if (pendingPeerWake != null &&
                    (pendingPeerWake!!.turnId.isEmpty() || trimmedTurnId.isEmpty() || pendingPeerWake!!.turnId == trimmedTurnId)
                ) {
                    pendingPeerWake = null
                }
                val resolvedHarness = msg.harness.ifBlank {
                    harnessByTurn[trimmedTurnId].orEmpty()
                }.ifBlank { sessionHarness }
                val streaming = msg.streaming ||
                    turnThoughts.any { !it.completed } ||
                    turnTools.any { isToolCallActive(it.status) } ||
                    turnWorkLogs.any { isToolCallActive(it.status) }

                val thoughtStartMs = turnThoughts
                    .mapNotNull { parseTimelineTimestampMs(it.timestamp).takeIf { ts -> ts > 0L } }
                    .minOrNull() ?: msgTsMs
                val fallbackAsstKey = msg.id.trim().takeIf { it.isNotEmpty() }
                    ?.let { "a-$it" }
                    ?: if (msg.seq > 0L) "a-${timeline.sessionId}-seq-${msg.seq}" else "a-${timeline.sessionId}-$idx"
                val stopReason = if (hasLaterAssistantInTurn[idx]) {
                    ""
                } else {
                    normalizeTurnStopReason(msg.stopReason, timeline.turns[trimmedTurnId]?.stopReason)
                }
                val block = TimelineDisplayItem.AssistantTurnBlock(
                    key = nextAssistantTurnKey(trimmedTurnId, fallbackAsstKey),
                    turnId = turnId,
                    harness = resolvedHarness,
                    message = msg,
                    thoughts = turnThoughts,
                    toolCalls = turnTools,
                    pinnedSubagents = turnSubagents,
                    regularWorkLogs = turnRegularLogs,
                    isStreaming = streaming,
                    isSyntheticPlaceholder = false,
                    thinkingStartedAtMs = thoughtStartMs,
                    showDiffSummary = false,
                    diffFilesCount = 0,
                    diffAdditions = 0,
                    diffDeletions = 0,
                    peerTrigger = peerTriggerByTurn[trimmedTurnId],
                    stopReason = stopReason,
                )
                val effectiveSeq = if (msg.lastSeq > msg.seq) msg.lastSeq else msg.seq
                val updatedTsMs = parseTimelineTimestampMs(msg.updatedAt)
                val effectiveTsMs = if (updatedTsMs > msgTsMs) updatedTsMs else msgTsMs
                lastAssistantIdx = normalEntries.size
                normalEntries.add(IndexedTimelineEntry(block, effectiveSeq, effectiveTsMs))
            }
        }
    }

    // Flush any remaining unattached thoughts/tools/worklogs by turnId into synthetic AssistantTurnBlocks
    // (critical for Turn 2+ before assistant message.delta arrives, as well as post-steer and
    // post-intermediate-message activity within an ongoing turn).
    val seenUnattached = HashSet<String>()
    fun flushRemainingTurn(tid: String) {
        if (!seenUnattached.add(tid)) return
        val settled = lastActiveTurnId.isNotEmpty() && tid != lastActiveTurnId
        emitSyntheticAssistantForTurn(tid, maxSeq = 0L, takeAll = true, settledByBarrier = settled)
    }
    thoughtsByTurn.forEach { (tid, bucket) ->
        if (bucket.hasRemaining()) flushRemainingTurn(tid)
    }
    toolsByTurn.forEach { (tid, bucket) ->
        if (bucket.hasRemaining()) flushRemainingTurn(tid)
    }
    workLogsByTurn.forEach { (tid, bucket) ->
        if (bucket.hasRemaining()) flushRemainingTurn(tid)
    }

    // Unkeyed thoughts / tool calls also project into their own synthetic AssistantTurnBlock
    if (unkeyedThoughts.isNotEmpty() || unkeyedTools.isNotEmpty()) {
        val keySeed = unkeyedThoughts.firstOrNull()?.thoughtId?.takeIf { it.isNotBlank() }?.let { "thought-$it" }
            ?: unkeyedTools.firstOrNull()?.toolCallId?.takeIf { it.isNotBlank() }?.let { "tool-$it" }
            ?: "unkeyed-${normalEntries.size}"
        val trimmedLastUserTurnId = lastUserTurnId.trim()
        val bindToLastUserTurn = trimmedLastUserTurnId.isNotEmpty() && trimmedLastUserTurnId !in assistantTurnSeen
        val liveSessionFallback = isSessionRunning &&
            ((bindToLastUserTurn && !isTurnCompleted(trimmedLastUserTurnId)) || trimmedLastUserTurnId.isEmpty())
        val streaming = unkeyedThoughts.any { !it.completed } ||
            unkeyedTools.any { isToolCallActive(it.status) } ||
            liveSessionFallback
        val seq = listOfNotNull(
            unkeyedThoughts.firstOrNull()?.seq?.takeIf { it > 0L },
            unkeyedTools.firstOrNull()?.seq?.takeIf { it > 0L },
        ).minOrNull() ?: 0L
        val tsMs = listOfNotNull(
            unkeyedThoughts.firstOrNull()?.timestamp?.let(::parseTimelineTimestampMs)?.takeIf { it > 0L },
            unkeyedTools.firstOrNull()?.timestamp?.let(::parseTimelineTimestampMs)?.takeIf { it > 0L },
        ).minOrNull() ?: 0L
        val unboundKey = "asst-pending-${timeline.sessionId}-$keySeed"
        val blockKey = if (bindToLastUserTurn) {
            nextAssistantTurnKey(trimmedLastUserTurnId, unboundKey)
        } else {
            unboundKey
        }
        val block = TimelineDisplayItem.AssistantTurnBlock(
            key = blockKey,
            turnId = if (bindToLastUserTurn) lastUserTurnId else "",
            harness = if (bindToLastUserTurn) lastUserHarness.ifBlank { sessionHarness } else sessionHarness,
            message = null,
            thoughts = unkeyedThoughts,
            toolCalls = unkeyedTools,
            pinnedSubagents = emptyList(),
            regularWorkLogs = emptyList(),
            isStreaming = streaming,
            isSyntheticPlaceholder = true,
            showDiffSummary = false,
            diffFilesCount = 0,
            diffAdditions = 0,
            diffDeletions = 0,
            peerTrigger = if (bindToLastUserTurn) peerTriggerByTurn[trimmedLastUserTurnId] else null,
        )
        if (bindToLastUserTurn || trimmedLastUserTurnId.isEmpty()) {
            pendingPeerWake = null
        }
        lastAssistantIdx = normalEntries.size
        normalEntries.add(IndexedTimelineEntry(block, seq, tsMs))
    }

    // Attach unkeyed WorkLog entries (separating pinned subagents from regular worklogs).
    // If a trailing user turn has arrived with worklog activity and no assistant block after it yet,
    // synthesize a streaming AssistantTurnBlock so worklogs never attach back onto a previous turn.
    if (unkeyedWorkLogs.isNotEmpty()) {
        val subagents = unkeyedWorkLogs.filter {
            it.kind.equals("subagent", ignoreCase = true) || it.subagent != null
        }
        val regularLogs = unkeyedWorkLogs.filterNot {
            it.kind.equals("subagent", ignoreCase = true) || it.subagent != null
        }
        if (lastAssistantIdx < 0 || lastUserIdx > lastAssistantIdx) {
            val turnKey = lastUserTurnId.ifBlank { "wl-${unkeyedWorkLogs.size}" }
            val synthBlock = TimelineDisplayItem.AssistantTurnBlock(
                key = nextAssistantTurnKey(lastUserTurnId, "asst-worklog-${timeline.sessionId}-$turnKey"),
                turnId = lastUserTurnId,
                harness = lastUserHarness.ifBlank { sessionHarness },
                message = null,
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = subagents,
                regularWorkLogs = regularLogs,
                isStreaming = (isSessionRunning && !isTurnCompleted(lastUserTurnId)) ||
                    unkeyedWorkLogs.any { isToolCallActive(it.status) },
                isSyntheticPlaceholder = true,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
                peerTrigger = peerTriggerByTurn[lastUserTurnId.trim()],
            )
            pendingPeerWake = null
            lastAssistantIdx = normalEntries.size
            normalEntries.add(IndexedTimelineEntry(synthBlock, lastUserSeq, lastUserTsMs))
        } else {
            val existingEntry = normalEntries[lastAssistantIdx]
            val existingBlock = existingEntry.item as TimelineDisplayItem.AssistantTurnBlock
            normalEntries[lastAssistantIdx] = existingEntry.copy(
                item = existingBlock.copy(
                    pinnedSubagents = existingBlock.pinnedSubagents + subagents,
                    regularWorkLogs = existingBlock.regularWorkLogs + regularLogs,
                    isStreaming = existingBlock.isStreaming || unkeyedWorkLogs.any { isToolCallActive(it.status) },
                ),
            )
        }
    }

    // Populate per-turn canonical/deduplicated ActivitySummary on every AssistantTurnBlock.
    val assistantIndices = normalEntries.indices.filter {
        normalEntries[it].item is TimelineDisplayItem.AssistantTurnBlock
    }
    val rawActivityBlockCountByTurn = HashMap<String, Int>()
    val lastAssistantIndexByTurn = HashMap<String, Int>()
    var blocksWithRawActivity = 0
    assistantIndices.forEach { idx ->
        val blk = normalEntries[idx].item as TimelineDisplayItem.AssistantTurnBlock
        val tid = blk.turnId.trim()
        if (tid.isNotEmpty()) {
            lastAssistantIndexByTurn[tid] = idx
        }
        val hasRaw = blk.toolCalls.isNotEmpty() || blk.pinnedSubagents.isNotEmpty() || blk.regularWorkLogs.isNotEmpty()
        if (hasRaw) {
            blocksWithRawActivity++
            if (tid.isNotEmpty()) {
                rawActivityBlockCountByTurn[tid] = (rawActivityBlockCountByTurn[tid] ?: 0) + 1
            }
        }
    }
    val turnsWithRawActivity = rawActivityBlockCountByTurn.keys
    val canonicalSummary = timeline.activitySummary
    if (blocksWithRawActivity == 0 && canonicalSummary != null && canonicalSummary.hasActivity) {
        if (lastAssistantIdx < 0 || lastUserIdx > lastAssistantIdx) {
            val turnKey = lastUserTurnId.ifBlank { "act-${canonicalSummary.totalCount}" }
            val synthBlock = TimelineDisplayItem.AssistantTurnBlock(
                key = nextAssistantTurnKey(lastUserTurnId, "asst-activity-${timeline.sessionId}-$turnKey"),
                turnId = lastUserTurnId,
                harness = lastUserHarness.ifBlank { sessionHarness },
                message = null,
                thoughts = emptyList(),
                toolCalls = emptyList(),
                pinnedSubagents = emptyList(),
                regularWorkLogs = emptyList(),
                activitySummary = canonicalSummary,
                isStreaming = (isSessionRunning && !isTurnCompleted(lastUserTurnId)) || canonicalSummary.activeCount > 0,
                isSyntheticPlaceholder = true,
                showDiffSummary = false,
                diffFilesCount = 0,
                diffAdditions = 0,
                diffDeletions = 0,
                peerTrigger = peerTriggerByTurn[lastUserTurnId.trim()],
            )
            pendingPeerWake = null
            lastAssistantIdx = normalEntries.size
            normalEntries.add(IndexedTimelineEntry(synthBlock, lastUserSeq, lastUserTsMs))
        } else {
            val existingEntry = normalEntries[lastAssistantIdx]
            val existingBlock = existingEntry.item as TimelineDisplayItem.AssistantTurnBlock
            normalEntries[lastAssistantIdx] = existingEntry.copy(
                item = existingBlock.copy(
                    activitySummary = canonicalSummary,
                    isStreaming = existingBlock.isStreaming || canonicalSummary.activeCount > 0,
                ),
            )
        }
    } else {
        val canonicalItemsByTurn = ActivitySummaryFallback.groupItemsByTurn(canonicalSummary)
        assistantIndices.forEach { idx ->
            val existingEntry = normalEntries[idx]
            val blk = existingEntry.item as TimelineDisplayItem.AssistantTurnBlock
            val turnWorkLogs = when {
                blk.pinnedSubagents.isEmpty() -> blk.regularWorkLogs
                blk.regularWorkLogs.isEmpty() -> blk.pinnedSubagents
                else -> blk.pinnedSubagents + blk.regularWorkLogs
            }
            val cleanTurnId = blk.turnId.trim()
            val blkHasRaw = blk.toolCalls.isNotEmpty() || turnWorkLogs.isNotEmpty()
            val allowTurnSummaryWithoutRaw = cleanTurnId !in turnsWithRawActivity &&
                (cleanTurnId.isEmpty() || lastAssistantIndexByTurn[cleanTurnId] == idx)
            val restrictToRawIds = cleanTurnId.isNotEmpty() &&
                (rawActivityBlockCountByTurn[cleanTurnId] ?: 0) > 1
            val summary = ActivitySummaryFallback.resolveForTurnIndexed(
                turnId = blk.turnId,
                itemsByTurn = canonicalItemsByTurn,
                turnToolCalls = blk.toolCalls,
                turnWorkLogs = turnWorkLogs,
                canonicalTimelineSummary = canonicalSummary,
                isSoleActivityTurn = blocksWithRawActivity == 1 && blkHasRaw,
                allowTurnSummaryWithoutRaw = allowTurnSummaryWithoutRaw,
                restrictToRawIds = restrictToRawIds,
            )
            if (summary.hasActivity) {
                normalEntries[idx] = existingEntry.copy(
                    item = blk.copy(activitySummary = summary),
                )
            }
        }
    }

    // Attach inline diff summary chip to the latest assistant turn block (Git workspaces only)
    if (isGitProject && lastAssistantIdx >= 0 && diff != null && diff.files.isNotEmpty()) {
        val existingEntry = normalEntries[lastAssistantIdx]
        val existingBlock = existingEntry.item as TimelineDisplayItem.AssistantTurnBlock
        val addTotal = diff.files.sumOf { it.additions.coerceAtLeast(0) }
            .takeIf { it > 0 } ?: diff.totalAdditions
        val delTotal = diff.files.sumOf { it.deletions.coerceAtLeast(0) }
            .takeIf { it > 0 } ?: diff.totalDeletions
        normalEntries[lastAssistantIdx] = existingEntry.copy(
            item = existingBlock.copy(
                showDiffSummary = true,
                diffFilesCount = diff.files.size,
                diffAdditions = addTotal,
                diffDeletions = delTotal,
            ),
        )
    }

    // Attach OMP-style per-turn token throughput & total token metrics to the final
    // assistant block of each turn so multi-segment turns do not duplicate footers.
    val lastAssistantByTurn = HashMap<String, Int>()
    val turnAllTexts = HashMap<String, StringBuilder>()
    val turnAllThoughts = HashMap<String, MutableList<ThoughtBlock>>()
    normalEntries.forEachIndexed { idx, entry ->
        val blk = entry.item as? TimelineDisplayItem.AssistantTurnBlock ?: return@forEachIndexed
        val tid = blk.turnId.trim()
        if (tid.isNotEmpty()) {
            lastAssistantByTurn[tid] = idx
            val msgContent = blk.message?.content.orEmpty()
            if (msgContent.isNotEmpty()) {
                val sb = turnAllTexts.getOrPut(tid) { StringBuilder() }
                if (sb.isNotEmpty()) sb.append('\n')
                sb.append(msgContent)
            }
            if (blk.thoughts.isNotEmpty()) {
                turnAllThoughts.getOrPut(tid) { mutableListOf() }.addAll(blk.thoughts)
            }
        }
    }
    normalEntries.indices.forEach { idx ->
        val existingEntry = normalEntries[idx]
        val blk = existingEntry.item as? TimelineDisplayItem.AssistantTurnBlock ?: return@forEach
        val tid = blk.turnId.trim()
        if (tid.isNotEmpty() && lastAssistantByTurn[tid] != idx) return@forEach
        val summary = if (tid.isNotEmpty()) timeline.turns[tid] else null
        val aggregatedMsg = if (tid.isNotEmpty() && turnAllTexts.containsKey(tid)) {
            val combinedText = turnAllTexts[tid]!!.toString()
            (blk.message ?: TimelineMessage(role = ProtocolConstants.ROLE_ASSISTANT, turnId = tid))
                .copy(content = combinedText)
        } else {
            blk.message
        }
        val aggregatedThoughts = if (tid.isNotEmpty() && turnAllThoughts.containsKey(tid)) {
            turnAllThoughts[tid]!!
        } else {
            blk.thoughts
        }
        val resolvedStopReason = blk.stopReason.ifEmpty {
            normalizeTurnStopReason(blk.message?.stopReason, summary?.stopReason)
        }
        val metrics = TurnMetricsFallback.computeTurnMetrics(
            harness = blk.harness,
            summary = summary,
            message = aggregatedMsg,
            thoughts = aggregatedThoughts,
            isStreaming = blk.isStreaming,
        )
        if (metrics != null || resolvedStopReason != blk.stopReason) {
            normalEntries[idx] = existingEntry.copy(
                item = blk.copy(
                    turnMetrics = metrics ?: blk.turnMetrics,
                    stopReason = resolvedStopReason,
                ),
            )
        }
    }

    // Interleave PeerMessage cards chronologically with a strict weak ordering
    // (required by JVM TimSort when peerMessages.size >= 32): valid timestamps first
    // in ascending order, then valid deliveredSeq in ascending order, then original index.
    val orderedPeers = if (timeline.peerMessages.size <= 1) {
        timeline.peerMessages
    } else {
        data class SortablePeer(
            val index: Int,
            val message: PeerMessage,
            val createdAtMs: Long,
        )
        timeline.peerMessages.mapIndexed { index, pm ->
            SortablePeer(
                index = index,
                message = pm,
                createdAtMs = parseTimelineTimestampMs(pm.createdAt),
            )
        }.sortedWith(
            Comparator { a, b ->
                val aHasTs = a.createdAtMs > 0L
                val bHasTs = b.createdAtMs > 0L
                if (aHasTs != bHasTs) {
                    return@Comparator if (aHasTs) -1 else 1
                }
                if (aHasTs && a.createdAtMs != b.createdAtMs) {
                    return@Comparator a.createdAtMs.compareTo(b.createdAtMs)
                }
                val aSeq = a.message.deliveredSeq
                val bSeq = b.message.deliveredSeq
                val aHasSeq = aSeq > 0L
                val bHasSeq = bSeq > 0L
                if (aHasSeq != bHasSeq) {
                    return@Comparator if (aHasSeq) -1 else 1
                }
                if (aHasSeq && aSeq != bSeq) {
                    return@Comparator aSeq.compareTo(bSeq)
                }
                a.index.compareTo(b.index)
            },
        ).map { it.message }
    }

    val peerById = if (orderedPeers.isEmpty() && syntheticPeerEntries.isEmpty()) {
        emptyMap()
    } else {
        LinkedHashMap<String, PeerMessage>(orderedPeers.size + syntheticPeerEntries.size).apply {
            orderedPeers.forEach { pm ->
                val id = pm.id.trim()
                if (id.isNotEmpty() && !containsKey(id)) {
                    put(id, pm)
                }
            }
            syntheticPeerEntries.forEach { entry ->
                val pm = (entry.item as? TimelineDisplayItem.PeerMessageItem)?.peerMessage ?: return@forEach
                val id = pm.id.trim()
                if (id.isNotEmpty() && !containsKey(id)) {
                    put(id, pm)
                }
            }
        }
    }
    val sessionById = if (peerById.isEmpty() || sessions.isEmpty()) {
        emptyMap()
    } else {
        HashMap<String, Session>(sessions.size).apply {
            sessions.forEach { sess ->
                if (!containsKey(sess.id)) {
                    put(sess.id, sess)
                }
            }
        }
    }
    fun resolveReplyContextIndexed(message: PeerMessage): PeerReplyContext? {
        val replyToId = message.replyToId.trim()
        if (replyToId.isEmpty() || peerById.isEmpty()) return null
        val parent = peerById[replyToId] ?: return null
        val parentSession = parent.fromSessionId.trim().takeIf { it.isNotEmpty() }?.let { sessionById[it] }
        return resolvePeerReplyContext(
            message = message,
            allPeerMessages = listOf(parent),
            fallbackLabel = peerFallbackLabel,
            presences = peerPresences,
            sessions = if (parentSession != null) listOf(parentSession) else emptyList(),
            isGitProject = isGitProject,
        )
    }

    val ephemeralSubagentChildIds = LocalPresenterRules.ephemeralSubagentCardChildIds(timeline.workLog)
    val realPeerEntries = orderedPeers.mapIndexedNotNull { idx, pm ->
        if (LocalPresenterRules.isSubsumedEphemeralSpawnPeerMessage(
                selfSessionId = timeline.sessionId,
                pm = pm,
                ephemeralChildIds = ephemeralSubagentChildIds,
            )
        ) {
            return@mapIndexedNotNull null
        }
        val rawPeerId = pm.id.trim()
        val peerKey = "peer-${rawPeerId.ifBlank { "${timeline.sessionId}-${pm.deliveredSeq}-$idx" }}"
        val replyCtx = resolveReplyContextIndexed(pm)
        val isWoke = rawPeerId.isNotEmpty() && rawPeerId in wokePeerIds
        val isSteered = rawPeerId.isNotEmpty() && rawPeerId in steeredPeerIds
        val trigSeq = triggerSeqByPeerId[rawPeerId] ?: 0L
        val trigTsMs = triggerTsByPeerId[rawPeerId] ?: 0L
        val pmTsMs = parseTimelineTimestampMs(pm.createdAt)
        val entrySeq = if ((isWoke || isSteered) && trigSeq > 0L) {
            trigSeq
        } else {
            pm.deliveredSeq.takeIf { it > 0L } ?: trigSeq
        }
        val entryTsMs = if ((isWoke || isSteered) && trigTsMs > 0L) {
            trigTsMs
        } else {
            pmTsMs.takeIf { it > 0L } ?: trigTsMs
        }
        IndexedTimelineEntry(
            item = TimelineDisplayItem.PeerMessageItem(
                key = peerKey,
                peerMessage = pm,
                wokeTurn = isWoke,
                steeredTurn = isSteered,
                replyToSender = replyCtx?.senderTag.orEmpty(),
                replyToSenderSessionId = replyCtx?.senderSessionId.orEmpty(),
                replyToPreview = replyCtx?.preview.orEmpty(),
            ),
            seq = entrySeq,
            tsMs = entryTsMs,
        )
    }

    val enrichedSyntheticPeerEntries = syntheticPeerEntries.map { entry ->
        val peerItem = entry.item as TimelineDisplayItem.PeerMessageItem
        val replyCtx = resolveReplyContextIndexed(peerItem.peerMessage)
        if (replyCtx != null) {
            entry.copy(
                item = peerItem.copy(
                    replyToSender = replyCtx.senderTag,
                    replyToSenderSessionId = replyCtx.senderSessionId,
                    replyToPreview = replyCtx.preview,
                ),
            )
        } else {
            entry
        }
    }

    val peerEntries = mergeOrderedTimelineEntries(
        orderIndexedTimelineEntries(realPeerEntries),
        orderIndexedTimelineEntries(enrichedSyntheticPeerEntries),
    )

    val merged = ArrayList<TimelineDisplayItem>(
        normalEntries.size + peerEntries.size + timeline.optimistic.size + 1,
    )
    var ni = 0
    var pi = 0
    while (ni < normalEntries.size && pi < peerEntries.size) {
        val p = peerEntries[pi]
        val n = normalEntries[ni]
        if (peerEntryBeforeNormalEntry(p, n)) {
            merged.add(p.item)
            pi++
        } else {
            merged.add(n.item)
            ni++
        }
    }
    while (ni < normalEntries.size) {
        merged.add(normalEntries[ni++].item)
    }
    while (pi < peerEntries.size) {
        merged.add(peerEntries[pi++].item)
    }

    // Append optimistic bubbles and structured lastError at tail
    timeline.optimistic.forEachIndexed { idx, opt ->
        val key = "opt-${opt.clientMsgId.ifBlank { idx.toString() }}"
        merged.add(TimelineDisplayItem.OptimisticTurnItem(key = key, optimistic = opt))
    }
    // When the remote host has confirmed a non-steered user or peer-woken turn (optimistic sending
    // bubble has cleared) and the session is actively running before any thought/tool/reply chunk
    // arrives, immediately project a synthetic streaming thinking placeholder matching desktop pool_bridge.go.
    if (isSessionRunning && timeline.lastError == null && timeline.optimistic.isEmpty() && merged.isNotEmpty()) {
        val lastTail = merged.last()
        if (lastTail is TimelineDisplayItem.UserTurnItem && !lastTail.message.steered) {
            val turnId = lastTail.message.turnId.trim()
            val turnDone = turnId.isNotEmpty() && timeline.turns[turnId]?.completed == true
            val hasAssistantForTurn = turnId.isNotEmpty() && (assistantSegmentCountByTurn[turnId] ?: 0) > 0
            if (!turnDone && !hasAssistantForTurn) {
                val candidateKey = nextAssistantTurnKey(
                    turnId,
                    "asst-pending-${timeline.sessionId}-${lastTail.key}",
                )
                if (merged.none { it.key == candidateKey }) {
                    merged.add(
                        TimelineDisplayItem.AssistantTurnBlock(
                            key = candidateKey,
                            turnId = turnId,
                            harness = lastTail.message.harness.ifBlank { sessionHarness },
                            message = null,
                            thoughts = emptyList(),
                            toolCalls = emptyList(),
                            pinnedSubagents = emptyList(),
                            regularWorkLogs = emptyList(),
                            isStreaming = true,
                            isSyntheticPlaceholder = true,
                            thinkingStartedAtMs = parseTimelineTimestampMs(lastTail.message.timestamp),
                            showDiffSummary = false,
                            diffFilesCount = 0,
                            diffAdditions = 0,
                            diffDeletions = 0,
                        ),
                    )
                }
            }
        } else if (lastTail is TimelineDisplayItem.UserTurnItem && lastTail.message.steered) {
            val turnId = lastTail.message.turnId.trim()
            if ((turnId.isEmpty() || !isTurnCompleted(turnId)) && !hasStreamingAssistantForTurn(merged, turnId)) {
                val keySeed = turnId.ifEmpty { lastTail.key }
                val candidateKey = "asst-pending-${timeline.sessionId}-$keySeed-steer-${lastTail.message.seq}"
                if (merged.none { it.key == candidateKey }) {
                    val resolvedHarness = lastTail.message.harness
                        .ifBlank { harnessByTurn[turnId].orEmpty() }
                        .ifBlank { sessionHarness }
                    val turnMetrics = if (turnId.isNotEmpty()) {
                        timeline.turns[turnId]?.let { summary ->
                            TurnMetricsFallback.computeTurnMetrics(
                                harness = resolvedHarness,
                                summary = summary,
                                message = null,
                                thoughts = emptyList(),
                                isStreaming = true,
                            )
                        }
                    } else {
                        null
                    }
                    clearLiveTurnMetricsForTurn(merged, turnId)
                    merged.add(
                        TimelineDisplayItem.AssistantTurnBlock(
                            key = candidateKey,
                            turnId = turnId,
                            harness = resolvedHarness,
                            message = null,
                            thoughts = emptyList(),
                            toolCalls = emptyList(),
                            pinnedSubagents = emptyList(),
                            regularWorkLogs = emptyList(),
                            isStreaming = true,
                            isSyntheticPlaceholder = true,
                            thinkingStartedAtMs = parseTimelineTimestampMs(lastTail.message.timestamp),
                            showDiffSummary = false,
                            diffFilesCount = 0,
                            diffAdditions = 0,
                            diffDeletions = 0,
                            turnMetrics = turnMetrics,
                        ),
                    )
                }
            }
        } else if (lastTail is TimelineDisplayItem.PeerMessageItem &&
            lastTail.steeredTurn &&
            lastActiveTurnId.isNotEmpty() &&
            !isTurnCompleted(lastActiveTurnId) &&
            !hasStreamingAssistantForTurn(merged, lastActiveTurnId)
        ) {
            val candidateKey = "asst-pending-${timeline.sessionId}-$lastActiveTurnId-peersteer-${lastTail.key}"
            if (merged.none { it.key == candidateKey }) {
                val resolvedHarness = harnessByTurn[lastActiveTurnId].orEmpty().ifBlank { sessionHarness }
                val turnMetrics = timeline.turns[lastActiveTurnId]?.let { summary ->
                    TurnMetricsFallback.computeTurnMetrics(
                        harness = resolvedHarness,
                        summary = summary,
                        message = null,
                        thoughts = emptyList(),
                        isStreaming = true,
                    )
                }
                clearLiveTurnMetricsForTurn(merged, lastActiveTurnId)
                merged.add(
                    TimelineDisplayItem.AssistantTurnBlock(
                        key = candidateKey,
                        turnId = lastActiveTurnId,
                        harness = resolvedHarness,
                        message = null,
                        thoughts = emptyList(),
                        toolCalls = emptyList(),
                        pinnedSubagents = emptyList(),
                        regularWorkLogs = emptyList(),
                        isStreaming = true,
                        isSyntheticPlaceholder = true,
                        thinkingStartedAtMs = parseTimelineTimestampMs(lastTail.peerMessage.createdAt),
                        showDiffSummary = false,
                        diffFilesCount = 0,
                        diffAdditions = 0,
                        diffDeletions = 0,
                        turnMetrics = turnMetrics,
                    ),
                )
            }
        } else if (pendingPeerWake != null) {
            val wake = pendingPeerWake!!
            val wakeTid = wake.turnId.trim()
            val turnDone = wakeTid.isNotEmpty() && timeline.turns[wakeTid]?.completed == true
            val hasAssistantForTurn = wakeTid.isNotEmpty() && (assistantSegmentCountByTurn[wakeTid] ?: 0) > 0
            if (!turnDone && !hasAssistantForTurn) {
                val candidateKey = nextAssistantTurnKey(
                    wakeTid,
                    "asst-pending-${timeline.sessionId}-${wake.keySeed}",
                )
                if (merged.none { it.key == candidateKey }) {
                    merged.add(
                        TimelineDisplayItem.AssistantTurnBlock(
                            key = candidateKey,
                            turnId = wake.turnId,
                            harness = wake.harness.ifBlank { sessionHarness },
                            message = null,
                            thoughts = emptyList(),
                            toolCalls = emptyList(),
                            pinnedSubagents = emptyList(),
                            regularWorkLogs = emptyList(),
                            isStreaming = true,
                            isSyntheticPlaceholder = true,
                            thinkingStartedAtMs = wake.timestampMs,
                            showDiffSummary = false,
                            diffFilesCount = 0,
                            diffAdditions = 0,
                            diffDeletions = 0,
                            peerTrigger = wake.trigger,
                        ),
                    )
                }
            }
        }
    }
    timeline.lastError?.let { err ->
        merged.add(TimelineDisplayItem.SessionErrorItem(key = "session-error-${timeline.sessionId}", payload = err))
    }

    return ensureUniqueTimelineDisplayKeys(merged)
}

// -----------------------------------------------------------------------------
// Desktop-Parity Timeline Auto-Scroll & Send-Scroll State Machine
// -----------------------------------------------------------------------------

internal const val TIMELINE_BOTTOM_ANCHOR_KEY = "__timeline_bottom_anchor__"

internal data class TimelineAutoScrollStructuralSignature(
    val sessionId: String,
    val itemCount: Int,
    val lastItemKey: String,
    val userAndOptimisticCount: Int,
    val queuedCount: Int,
    val isRunning: Boolean,
    val liveStatusPhase: String = "",
    val liveStatusDetailKey: String = "",
    val lazyRowCount: Int = itemCount,
)

internal data class TimelineAutoScrollSignature(
    val sessionId: String,
    val itemCount: Int,
    val lastItemKey: String,
    val userAndOptimisticCount: Int,
    val tailContentWeight: Int,
    val queuedCount: Int,
    val isRunning: Boolean,
    val liveStatusPhase: String = "",
    val liveStatusDetailKey: String = "",
    val lazyRowCount: Int = itemCount,
) {
    fun toStructuralSignature(): TimelineAutoScrollStructuralSignature =
        TimelineAutoScrollStructuralSignature(
            sessionId = sessionId,
            itemCount = itemCount,
            lastItemKey = lastItemKey,
            userAndOptimisticCount = userAndOptimisticCount,
            queuedCount = queuedCount,
            isRunning = isRunning,
            liveStatusPhase = liveStatusPhase,
            liveStatusDetailKey = liveStatusDetailKey,
            lazyRowCount = lazyRowCount,
        )
}

private fun timelineItemContentWeight(item: TimelineDisplayItem): Int =
    when (item) {
        is TimelineDisplayItem.AssistantTurnBlock -> {
            val msgWeight = (item.message?.content?.length ?: 0) + (if (!item.isSyntheticPlaceholder) 5 else 0)
            val thoughtWeight = item.thoughts.sumOf { tb ->
                tb.content.length + 11 + (if (tb.completed) 17 else 0)
            }
            val toolWeight = item.toolCalls.sumOf { tc ->
                tc.name.length + tc.output.length + tc.additions + tc.deletions + 31 +
                    (if (isToolCallActive(tc.status)) 0 else 19)
            }
            val completedActivities = (item.activitySummary.totalCount - item.activitySummary.activeCount)
                .coerceAtLeast(0)
            val activityWeight = item.activitySummary.totalCount * 23 +
                completedActivities * 13 +
                item.activitySummary.editedFileCount * 7 +
                item.activitySummary.failedCount * 5 +
                item.activitySummary.items.sumOf { act ->
                    act.title.length + act.summary.length + act.output.length + act.command.length +
                        act.filePaths.size * 7 + (if (act.active || isToolCallActive(act.status)) 0 else 11)
                }
            val workLogWeight = item.regularWorkLogs.sumOf { wl ->
                wl.title.length + wl.summary.length + 11 + (if (isToolCallActive(wl.status)) 0 else 7)
            } + item.pinnedSubagents.sumOf { wl ->
                wl.title.length + wl.summary.length + 19 + (if (isToolCallActive(wl.status)) 0 else 7)
            }
            val diffWeight = if (item.showDiffSummary) {
                29 + item.diffFilesCount * 5 + item.diffAdditions + item.diffDeletions
            } else {
                0
            }
            val metricsWeight = if (item.turnMetrics?.hasDisplayData == true) {
                if (item.turnMetrics.isLive) {
                    if (item.turnMetrics.tokensPerSec > 0.0) 9 else 7
                } else {
                    13
                }
            } else {
                0
            }
            msgWeight + thoughtWeight + toolWeight + activityWeight + workLogWeight + diffWeight + metricsWeight +
                item.stopReason.length * 3
        }
        is TimelineDisplayItem.UserTurnItem -> {
            item.message.content.length +
                item.message.attachments.size * 13 +
                item.message.annotations.size * 17
        }
        is TimelineDisplayItem.OptimisticTurnItem -> {
            item.optimistic.text.length +
                item.optimistic.attachments.size * 13 +
                item.optimistic.annotations.size * 17 +
                (if (item.optimistic.deliveryFailed) 23 else 0)
        }
        is TimelineDisplayItem.PeerMessageItem -> {
            item.peerMessage.body.length + item.peerMessage.artifacts.size * 11
        }
        is TimelineDisplayItem.SystemMessageItem -> item.message.content.length
        is TimelineDisplayItem.SessionErrorItem -> item.payload.error.message.length
    }

internal fun computeTimelineAutoScrollSignature(
    sessionId: String,
    items: List<TimelineDisplayItem>,
    queuedCount: Int,
    isRunning: Boolean,
    liveStatusPhase: String = "",
    liveStatusDetailKey: String = "",
    lazyRowCount: Int = items.size,
): TimelineAutoScrollSignature {
    var userAndOptCount = 0
    items.forEach { item ->
        if (item is TimelineDisplayItem.UserTurnItem || item is TimelineDisplayItem.OptimisticTurnItem) {
            userAndOptCount++
        }
    }
    val tailStart = (items.size - 3).coerceAtLeast(0)
    var tailWeight = 0
    for (idx in tailStart until items.size) {
        tailWeight += timelineItemContentWeight(items[idx])
    }
    return TimelineAutoScrollSignature(
        sessionId = sessionId,
        itemCount = items.size,
        lastItemKey = items.lastOrNull()?.key.orEmpty(),
        userAndOptimisticCount = userAndOptCount,
        tailContentWeight = tailWeight,
        queuedCount = queuedCount,
        isRunning = isRunning,
        liveStatusPhase = liveStatusPhase,
        liveStatusDetailKey = liveStatusDetailKey,
        lazyRowCount = lazyRowCount,
    )
}

@Stable
private class TimelineAutoScrollController(
    private val getAutoFollow: () -> Boolean,
    val nestedScrollConnection: NestedScrollConnection,
    val onUserMessageSubmitted: () -> Unit,
    val onBottomContentHeightIncreased: (Int) -> Unit,
    val jumpToBottom: (CoroutineScope) -> Unit,
    val disengageAutoFollow: () -> Unit,
) {
    val autoFollow: Boolean
        get() = getAutoFollow()
}

@Composable
private fun rememberTimelineAutoScrollController(
    sessionKey: String,
    listState: LazyListState,
    items: List<TimelineDisplayItem>,
    queuedCount: Int,
    isRunning: Boolean,
    composerDockHeight: Dp,
    isChatPaneActive: Boolean = true,
    isSearchActive: Boolean = false,
    reducedMotion: Boolean = false,
    liveStatusPhase: String = "",
    liveStatusDetailKey: String = "",
    headerItemCount: Int = 0,
    lazyRowCount: Int = items.size,
): TimelineAutoScrollController {
    val autoScrollSig = remember(
        sessionKey,
        items,
        queuedCount,
        isRunning,
        liveStatusPhase,
        liveStatusDetailKey,
        lazyRowCount,
    ) {
        computeTimelineAutoScrollSignature(
            sessionId = sessionKey,
            items = items,
            queuedCount = queuedCount,
            isRunning = isRunning,
            liveStatusPhase = liveStatusPhase,
            liveStatusDetailKey = liveStatusDetailKey,
            lazyRowCount = lazyRowCount,
        )
    }

    val autoScrollStructuralSig = remember(autoScrollSig) {
        autoScrollSig.toStructuralSignature()
    }

    var autoFollow by remember(sessionKey) { mutableStateOf(true) }
    var hasInitialScrolled by remember(sessionKey) { mutableStateOf(false) }
    var sendScrollTrigger by remember(sessionKey) { mutableIntStateOf(0) }
    var prevUserTurnCount by remember(sessionKey) { mutableIntStateOf(-1) }
    var isSendAnimating by remember(sessionKey) { mutableStateOf(false) }
    var isJumpAnimating by remember(sessionKey) { mutableStateOf(false) }
    var userScrollingTowardLatest by remember(sessionKey) { mutableStateOf(false) }

    val currentItemCount by rememberUpdatedState(lazyRowCount)
    val currentHeaderItemCount by rememberUpdatedState(headerItemCount)
    val currentReducedMotion by rememberUpdatedState(reducedMotion)
    val currentSig by rememberUpdatedState(autoScrollSig)
    val currentIsChatPaneActive by rememberUpdatedState(isChatPaneActive)
    val currentIsSearchActive by rememberUpdatedState(isSearchActive)
    val controllerScope = rememberCoroutineScope()

    val nestedScrollConnection = remember(sessionKey, listState) {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                // Finger dragging downward (available.y > 0.5f) scrolls viewport UP toward older history:
                // immediately disengage autoFollow so slow 120Hz drags reading history are never hijacked.
                if (source == NestedScrollSource.UserInput) {
                    if (available.y > 0.5f) {
                        userScrollingTowardLatest = false
                        if (listState.canScrollBackward || listState.canScrollForward) {
                            autoFollow = false
                        }
                    } else if (available.y < -0.5f) {
                        userScrollingTowardLatest = true
                    }
                }
                return Offset.Zero
            }

            override fun onPostScroll(
                consumed: Offset,
                available: Offset,
                source: NestedScrollSource,
            ): Offset {
                if (source == NestedScrollSource.UserInput &&
                    userScrollingTowardLatest &&
                    !listState.canScrollForward
                ) {
                    autoFollow = true
                }
                return Offset.Zero
            }
        }
    }

    // Re-engage autoFollow automatically when a user downward scroll/fling reaches the bottom
    LaunchedEffect(sessionKey, listState) {
        snapshotFlow {
            Triple(listState.isScrollInProgress, listState.canScrollForward, listState.canScrollBackward)
        }.collect { (_, canForward, canBackward) ->
            if (!hasInitialScrolled || currentItemCount == 0) return@collect
            if (!canForward && (!canBackward || userScrollingTowardLatest)) {
                autoFollow = true
            }
        }
    }

    fun fallbackBottomAnchorIndex(): Int = (currentItemCount + currentHeaderItemCount).coerceAtLeast(0)

    fun resolvedBottomAnchorIndex(): Int {
        val total = listState.layoutInfo.totalItemsCount
        val fallback = fallbackBottomAnchorIndex()
        val maxIdx = if (total > 0) total - 1 else fallback
        return fallback.coerceAtMost(maxIdx).coerceAtLeast(0)
    }

    // 1) Initial Session Entry Scroll
    LaunchedEffect(sessionKey, isChatPaneActive, lazyRowCount > 0) {
        if (isChatPaneActive && lazyRowCount > 0 && !hasInitialScrolled) {
            val targetIdx = fallbackBottomAnchorIndex()
            val anchorVisible = listState.layoutInfo.visibleItemsInfo
                .lastOrNull()?.key == TIMELINE_BOTTOM_ANCHOR_KEY
            val alreadyAtTail = listState.firstVisibleItemIndex >= targetIdx ||
                (anchorVisible && !listState.canScrollForward)
            if (!alreadyAtTail) {
                listState.scrollToItem(targetIdx)
            }
            hasInitialScrolled = true
            autoFollow = true
            prevUserTurnCount = currentSig.userAndOptimisticCount
        }
    }

    // 2a) Detect external / optimistic user turn advancement even if submitted outside composer button
    LaunchedEffect(sessionKey, autoScrollSig.userAndOptimisticCount) {
        if (hasInitialScrolled &&
            prevUserTurnCount >= 0 &&
            autoScrollSig.userAndOptimisticCount > prevUserTurnCount
        ) {
            autoFollow = true
            userScrollingTowardLatest = true
            sendScrollTrigger++
        }
        prevUserTurnCount = autoScrollSig.userAndOptimisticCount
    }

    // 2b) User Sends Message -> Smooth Upward Page Scroll placing new user prompt above composer dock
    LaunchedEffect(sessionKey, sendScrollTrigger) {
        if (sendScrollTrigger > 0 && currentItemCount > 0) {
            autoFollow = true
            userScrollingTowardLatest = true
            withFrameNanos { }
            val anchorIdx = fallbackBottomAnchorIndex().coerceAtLeast(
                (listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(0),
            )
            if (currentReducedMotion) {
                listState.scrollToItem(anchorIdx)
            } else {
                isSendAnimating = true
                try {
                    listState.animateScrollToItem(anchorIdx)
                } finally {
                    isSendAnimating = false
                }
                if (autoFollow && currentItemCount > 0) {
                    listState.scrollToItem(resolvedBottomAnchorIndex())
                }
            }
        }
    }

    // Growth that arrived while a fling was still decaying is dropped by the
    // per-frame follower. Catch up once the scroll settles, if the user is
    // still pinned to the tail.
    LaunchedEffect(sessionKey, listState) {
        var wasScrolling = false
        snapshotFlow { listState.isScrollInProgress }
            .collect { scrolling ->
                val ended = wasScrolling && !scrolling
                wasScrolling = scrolling
                if (!ended || !hasInitialScrolled || currentItemCount == 0) return@collect
                if (autoFollow &&
                    listState.canScrollForward &&
                    !isSendAnimating &&
                    !isJumpAnimating &&
                    currentIsChatPaneActive &&
                    !currentIsSearchActive
                ) {
                    listState.scrollToItem(resolvedBottomAnchorIndex())
                }
            }
    }

    // 3) Structural Timeline Follow (immediate pre-frame scroll + post-layout catch-up).
    // Streaming content growth is excluded from this key so tokens don't restart the double
    // scrollToItem effect; onBottomContentHeightIncreased handles coalesced per-frame follow.
    LaunchedEffect(sessionKey, isChatPaneActive, autoScrollStructuralSig) {
        if (hasInitialScrolled &&
            autoFollow &&
            !isSendAnimating &&
            !isJumpAnimating &&
            isChatPaneActive &&
            !isSearchActive &&
            currentItemCount > 0
        ) {
            val preAnchorIdx = resolvedBottomAnchorIndex()
            val preAnchorVisible = listState.layoutInfo.visibleItemsInfo
                .lastOrNull()?.key == TIMELINE_BOTTOM_ANCHOR_KEY
            if (listState.canScrollForward || !preAnchorVisible) {
                listState.scrollToItem(preAnchorIdx)
            }
            withFrameNanos { }
            if (!autoFollow || isSendAnimating || isJumpAnimating || !isChatPaneActive || isSearchActive || currentItemCount == 0) {
                return@LaunchedEffect
            }
            val anchorIdx = resolvedBottomAnchorIndex()
            val anchorVisibleNow = listState.layoutInfo.visibleItemsInfo
                .lastOrNull()?.key == TIMELINE_BOTTOM_ANCHOR_KEY
            if (listState.canScrollForward || !anchorVisibleNow) {
                listState.scrollToItem(anchorIdx)
            }
        }
    }

    // 3b) Coalesced composer-dock height settle: reacts after dock/tray height animations settle
    // instead of cancelling and re-invoking scrollToItem on every animation frame during turn completion.
    val currentComposerDockHeight by rememberUpdatedState(composerDockHeight)
    LaunchedEffect(sessionKey, isChatPaneActive) {
        snapshotFlow { currentComposerDockHeight }
            .distinctUntilChanged()
            .collect {
                if (!hasInitialScrolled ||
                    !autoFollow ||
                    isSendAnimating ||
                    isJumpAnimating ||
                    !isChatPaneActive ||
                    currentIsSearchActive ||
                    currentItemCount <= 0
                ) {
                    return@collect
                }
                withFrameNanos { }
                if (!autoFollow ||
                    isSendAnimating ||
                    isJumpAnimating ||
                    !currentIsChatPaneActive ||
                    currentIsSearchActive ||
                    currentItemCount <= 0 ||
                    listState.isScrollInProgress
                ) {
                    return@collect
                }
                val anchorIdx = resolvedBottomAnchorIndex()
                val anchorVisibleNow = listState.layoutInfo.visibleItemsInfo
                    .lastOrNull()?.key == TIMELINE_BOTTOM_ANCHOR_KEY
                if (listState.canScrollForward || !anchorVisibleNow) {
                    listState.scrollToItem(anchorIdx)
                }
            }
    }

    return remember(sessionKey, listState, controllerScope) {
        var pendingBottomGrowthPx = 0
        var bottomGrowthDrainScheduled = false
        var bottomGrowthJob: Job? = null
        TimelineAutoScrollController(
            getAutoFollow = { autoFollow },
            nestedScrollConnection = nestedScrollConnection,
            onUserMessageSubmitted = {
                autoFollow = true
                userScrollingTowardLatest = true
                sendScrollTrigger++
            },
            onBottomContentHeightIncreased = { deltaPx ->
                if (deltaPx > 0 &&
                    hasInitialScrolled &&
                    autoFollow &&
                    !isSendAnimating &&
                    !isJumpAnimating &&
                    currentIsChatPaneActive &&
                    !currentIsSearchActive &&
                    !listState.isScrollInProgress &&
                    currentItemCount > 0
                ) {
                    pendingBottomGrowthPx += deltaPx
                    if (!bottomGrowthDrainScheduled) {
                        bottomGrowthDrainScheduled = true
                        bottomGrowthJob?.cancel()
                        bottomGrowthJob = controllerScope.launch {
                            try {
                                withFrameNanos { }
                                val totalDelta = pendingBottomGrowthPx
                                pendingBottomGrowthPx = 0
                                bottomGrowthDrainScheduled = false
                                if (totalDelta > 0 &&
                                    hasInitialScrolled &&
                                    autoFollow &&
                                    !isSendAnimating &&
                                    !isJumpAnimating &&
                                    currentIsChatPaneActive &&
                                    !currentIsSearchActive &&
                                    !listState.isScrollInProgress &&
                                    currentItemCount > 0
                                ) {
                                    val anchorIdx = resolvedBottomAnchorIndex()
                                    val anchorVisible = listState.layoutInfo.visibleItemsInfo
                                        .lastOrNull()?.key == TIMELINE_BOTTOM_ANCHOR_KEY
                                    if (listState.canScrollForward || !anchorVisible) {
                                        listState.scrollToItem(anchorIdx)
                                    }
                                }
                            } finally {
                                bottomGrowthDrainScheduled = false
                            }
                        }
                    }
                }
            },
            jumpToBottom = { scope ->
                autoFollow = true
                userScrollingTowardLatest = true
                if (currentItemCount > 0) {
                    scope.launch {
                        val anchorIdx = resolvedBottomAnchorIndex()
                        if (currentReducedMotion) {
                            listState.scrollToItem(anchorIdx)
                        } else {
                            isJumpAnimating = true
                            try {
                                listState.animateScrollToItem(anchorIdx)
                            } finally {
                                isJumpAnimating = false
                            }
                            if (autoFollow && currentItemCount > 0) {
                                val latestIdx = fallbackBottomAnchorIndex().coerceAtLeast(
                                    (listState.layoutInfo.totalItemsCount - 1).coerceAtLeast(0),
                                )
                                if (listState.canScrollForward) {
                                    listState.scrollToItem(latestIdx)
                                }
                            }
                        }
                    }
                }
            },
            disengageAutoFollow = {
                autoFollow = false
                userScrollingTowardLatest = false
            },
        )
    }
}

private enum class ThreadPane {
    CHAT,
    ARTIFACTS,
    DIFF,
    FILES,
    PLAN,
}

private enum class ActiveComposerSheet {
    NONE,
    ATTACH,
    ACCESS_PLAN,
    WHERE,
    MODEL_EFFORT,
}

private enum class ActiveSessionModal {
    NONE,
    COMMIT_MERGE,
    HANDOFF,
    PEERS,
    MEMORIES,
}

private const val MARKDOWN_OUTLINE_CACHE_MAX_CHARS: Int = 524_288
private const val COLD_SYNC_SEGMENT_BUDGET_CHARS: Int = 16_384
private const val PATCH_STATS_FNV_OFFSET_BASIS: Int = -2128831035 // 0x811c9dc5
private const val PATCH_STATS_FNV_PRIME: Int = 16777619          // 0x01000193

internal data class MarkdownSegmentCacheKey(
    val contentLength: Int,
    val contentHash: Int,
    val isStreaming: Boolean,
    val hasImageLoader: Boolean,
)

internal data class StreamingMarkdownSegmentKey(
    val itemKey: String,
    val contentLength: Int,
    val contentHash: Int,
    val hasImageLoader: Boolean,
)

internal fun shouldCacheTimelineMarkdownSegment(isStreaming: Boolean): Boolean = !isStreaming

internal fun markdownSegmentCacheKeyOf(
    content: String,
    isStreaming: Boolean,
    hasImageLoader: Boolean,
): MarkdownSegmentCacheKey = MarkdownSegmentCacheKey(
    contentLength = content.length,
    contentHash = fastStringHash(content),
    isStreaming = isStreaming,
    hasImageLoader = hasImageLoader,
)

internal data class PatchStatsCacheKey(
    val length: Int,
    val headTailHash: Int,
    val fullHash: Int,
)

internal fun patchStatsCacheKeyOf(patch: String): PatchStatsCacheKey {
    val len = patch.length
    var full = PATCH_STATS_FNV_OFFSET_BASIS
    for (i in 0 until len) {
        full = (full xor patch[i].code) * PATCH_STATS_FNV_PRIME
    }
    return PatchStatsCacheKey(
        length = len,
        headTailHash = fastStringHash(patch),
        fullHash = full,
    )
}

private val markdownOutlineCache = BoundedLruCache<String, List<OutlineHeadingDto>>(128)
private val markdownSegmentCache = BoundedLruCache<MarkdownSegmentCacheKey, MarkdownSegmentedDocument>(
    maxEntries = 128,
    maxTotalWeight = 2L * 1024 * 1024,
    weightOf = { key, doc -> key.contentLength * 2 + doc.slices.size * 512 },
)
private val unifiedPatchStatsCache = BoundedLruCache<PatchStatsCacheKey, List<DiffFileStat>>(32)

internal fun getCachedUnifiedPatchStats(patch: String): List<DiffFileStat>? =
    if (patch.isBlank()) emptyList() else unifiedPatchStatsCache.get(patchStatsCacheKeyOf(patch))

internal fun putCachedUnifiedPatchStats(patch: String, stats: List<DiffFileStat>) {
    if (patch.isBlank()) return
    unifiedPatchStatsCache.put(patchStatsCacheKeyOf(patch), stats)
}

internal fun unifiedPatchStatsCacheSize(): Int = unifiedPatchStatsCache.size()

internal fun clearThreadTimelineUiCaches() {
    markdownOutlineCache.clear()
    markdownSegmentCache.clear()
    unifiedPatchStatsCache.clear()
    approvalBoundaryCache.clear()
    timelineProjectionCache.clear()
}

private data class ApprovalBoundaryCacheKey(
    val approvalId: String,
    val sessionId: String,
    val kind: String,
    val command: String,
    val cwd: String,
    val filePath: String,
    val filePaths: List<String>,
    val rootPath: String,
)

private val approvalBoundaryCache = BoundedLruCache<ApprovalBoundaryCacheKey, String>(64)

internal data class ScopedPeerSessionSummary(
    val id: String,
    val parentSessionId: String,
    val title: String,
    val harness: String,
    val branch: String,
)

internal data class ScopedPeerPresenceSummary(
    val sessionId: String,
    val title: String,
    val harness: String,
    val branch: String,
)

internal data class TimelineDiffSummary(
    val filesCount: Int,
    val additions: Int,
    val deletions: Int,
)

internal data class TimelineContentFingerprint(
    val timelineSessionId: String,
    val messageCount: Int,
    val streamingMessageCount: Int,
    val totalMessageContentChars: Long,
    val firstMessageMetaHash: Int,
    val lastMessageKey: String,
    val lastMessageSeq: Long,
    val lastMessageLen: Int,
    val lastMessageStreaming: Boolean,
    val lastMessageContentHash: Int,
    val messagesMetaHash: Int,
    val tailAndStreamingMessageHash: Int,
    val thoughtCount: Int,
    val uncompletedThoughtCount: Int,
    val totalThoughtContentChars: Long,
    val lastThoughtLen: Int,
    val lastThoughtCompleted: Boolean,
    val thoughtsMetaHash: Int,
    val tailAndActiveThoughtHash: Int,
    val toolCount: Int,
    val activeToolCount: Int,
    val lastToolStatus: String,
    val toolsMetaHash: Int,
    val tailAndActiveToolHash: Int,
    val workLogCount: Int,
    val activeWorkLogCount: Int,
    val workLogsMetaHash: Int,
    val tailAndActiveWorkLogHash: Int,
    val hasActivitySummary: Boolean,
    val activitySummaryCommandCount: Int,
    val activitySummaryToolCount: Int,
    val activitySummaryEditedFileCount: Int,
    val activitySummarySubagentCount: Int,
    val activitySummaryTotal: Int,
    val activitySummaryActive: Int,
    val activitySummaryActiveCommandCount: Int,
    val activitySummaryFailedCount: Int,
    val activitySummaryEditedFilesCount: Int,
    val activitySummaryItemsCount: Int,
    val activitySummaryItemsMetaHash: Int,
    val activitySummaryTailAndActiveHash: Int,
    val optimisticCount: Int,
    val optimisticHash: Int,
    val turnsCount: Int,
    val completedTurnsCount: Int,
    val turnsHashXor: Long,
    val turnsHashSum: Long,
    val lastErrorKey: String,
    val peerMessagesCount: Int,
    val lastPeerMessageId: String,
    val peerMessagesMetaHash: Int,
    val tailPeerMessagesHash: Int,
)

private data class TimelineProjectionOuterKey(
    val sessionId: String,
    val sessionHarness: String,
    val isSessionRunning: Boolean,
    val peerFallbackLabel: String,
    val diffSummary: TimelineDiffSummary?,
    val peerSessionSummaries: List<ScopedPeerSessionSummary>,
    val peerPresenceSummaries: List<ScopedPeerPresenceSummary>,
    val isGitProject: Boolean = true,
)

private data class TimelineProjectionFingerprint(
    val outerKey: TimelineProjectionOuterKey,
    val contentFingerprint: TimelineContentFingerprint,
)

private data class TimelineProjectionCacheEntry(
    val outerKey: TimelineProjectionOuterKey,
    val fingerprint: TimelineProjectionFingerprint,
    val timeline: SessionTimeline,
    val items: List<TimelineDisplayItem>,
)

private val timelineProjectionCache = BoundedLruCache<String, TimelineProjectionCacheEntry>(16)

private fun hashStringSlice(s: String, start: Int, end: Int): Int {
    var h = 0
    var i = start
    while (i < end) {
        h = 31 * h + s[i].code
        i++
    }
    return h
}

private fun fastStringHash(s: String): Int {
    val len = s.length
    if (len == 0) return 0
    if (len <= 4096) return s.hashCode()
    var h = len
    h = 31 * h + hashStringSlice(s, 0, 512)
    val mid = (len - 512) / 2
    h = 31 * h + hashStringSlice(s, mid, mid + 512)
    h = 31 * h + hashStringSlice(s, len - 512, len)
    return h
}

private fun hashSubagentCollab(c: SubagentCollab): Int {
    var h = 17
    h = 31 * h + c.kind.hashCode()
    h = 31 * h + c.childSessionId.hashCode()
    h = 31 * h + c.role.hashCode()
    h = 31 * h + c.harness.hashCode()
    h = 31 * h + c.displayName.hashCode()
    h = 31 * h + c.nameSource.hashCode()
    h = 31 * h + c.monogram.hashCode()
    h = 31 * h + c.ordinal
    h = 31 * h + c.toneIndex
    h = 31 * h + c.summary.length
    h = 31 * h + fastStringHash(c.summary)
    h = 31 * h + c.brief.length
    h = 31 * h + fastStringHash(c.brief)
    h = 31 * h + (if (c.briefTruncated) 1 else 0)
    h = 31 * h + c.briefOriginalBytes
    h = 31 * h + c.typeCode.hashCode()
    h = 31 * h + c.typeRaw.hashCode()
    h = 31 * h + c.modelCode.hashCode()
    h = 31 * h + c.modelRaw.hashCode()
    h = 31 * h + c.modelDisplay.hashCode()
    h = 31 * h + c.effort.hashCode()
    h = 31 * h + (if (c.ephemeral) 1 else 0)
    h = 31 * h + c.workspaceCode.hashCode()
    h = 31 * h + c.phase.hashCode()
    h = 31 * h + c.conversationId.hashCode()
    h = 31 * h + c.handoff.length
    h = 31 * h + fastStringHash(c.handoff)
    h = 31 * h + c.recipient.hashCode()
    h = 31 * h + c.linkedItemId.hashCode()

    val sections = c.briefSections
    h = 31 * h + sections.size
    for (i in sections.indices) {
        val sec = sections[i]
        h = 31 * h + sec.kind.hashCode()
        h = 31 * h + sec.heading.hashCode()
        h = 31 * h + sec.body.length
        h = 31 * h + fastStringHash(sec.body)
    }

    val subTasks = c.subTasks
    h = 31 * h + subTasks.size
    for (i in subTasks.indices) {
        val st = subTasks[i]
        h = 31 * h + st.name.hashCode()
        h = 31 * h + st.agent.hashCode()
        h = 31 * h + st.task.length
        h = 31 * h + fastStringHash(st.task)
    }

    val updates = c.updates
    h = 31 * h + updates.size
    for (i in updates.indices) {
        val upd = updates[i]
        h = 31 * h + upd.at.hashCode()
        h = 31 * h + upd.text.length
        h = 31 * h + fastStringHash(upd.text)
    }

    val followUps = c.followUps
    h = 31 * h + followUps.size
    for (i in followUps.indices) {
        val fu = followUps[i]
        h = 31 * h + fu.itemId.hashCode()
        h = 31 * h + fu.at.hashCode()
        h = 31 * h + fu.text.length
        h = 31 * h + fastStringHash(fu.text)
    }

    val m = c.metrics
    if (m != null) {
        h = 31 * h + 1
        h = 31 * h + m.costUsd.toBits().hashCode()
        h = 31 * h + m.costSource.hashCode()
        h = 31 * h + m.tokensPerSec.toBits().hashCode()
        h = 31 * h + m.throughputTier.hashCode()
        h = 31 * h + m.totalTokens.hashCode()
        h = 31 * h + m.inputTokens.hashCode()
        h = 31 * h + m.outputTokens.hashCode()
        h = 31 * h + m.reasoningTokens.hashCode()
        h = 31 * h + m.cachedTokens.hashCode()
        h = 31 * h + m.cacheWriteTokens.hashCode()
        h = 31 * h + m.durationMs.hashCode()
        h = 31 * h + m.activeStreamMs.hashCode()
        h = 31 * h + m.ttftMs.hashCode()
    }
    return h
}

private fun hashSubagentRunMeta(meta: SubagentRunMeta): Int {
    var h = 17
    h = 31 * h + meta.childSessionId.hashCode()
    h = 31 * h + meta.role.hashCode()
    h = 31 * h + meta.harness.hashCode()
    h = 31 * h + meta.model.hashCode()
    h = 31 * h + meta.reasoningEffort.hashCode()
    h = 31 * h + (if (meta.ephemeral) 1 else 0)
    h = 31 * h + meta.prompt.length
    h = 31 * h + fastStringHash(meta.prompt)
    h = 31 * h + meta.finalReply.length
    h = 31 * h + fastStringHash(meta.finalReply)
    h = 31 * h + meta.durationMs.hashCode()
    h = 31 * h + meta.activeStreamMs.hashCode()
    h = 31 * h + meta.ttftMs.hashCode()
    h = 31 * h + meta.tokensPerSec.toBits().hashCode()
    val u = meta.usage
    if (u != null) {
        h = 31 * h + 1
        h = 31 * h + u.inputTokens.hashCode()
        h = 31 * h + u.outputTokens.hashCode()
        h = 31 * h + u.reasoningTokens.hashCode()
        h = 31 * h + u.cachedTokens.hashCode()
        h = 31 * h + u.cacheWriteTokens.hashCode()
        h = 31 * h + u.costUsd.toBits().hashCode()
        h = 31 * h + u.costSource.hashCode()
        h = 31 * h + u.contextTokens.hashCode()
        h = 31 * h + u.contextWindow.hashCode()
    }
    return h
}

internal fun computeTimelineContentFingerprint(timeline: SessionTimeline): TimelineContentFingerprint {
    val messages = timeline.messages
    val msgCount = messages.size
    val msgTailStart = (msgCount - 2).coerceAtLeast(0)
    var streamingMessageCount = 0
    var totalMessageContentChars = 0L
    var messagesMetaHash = 1
    var tailAndStreamingMessageHash = 1
    for (idx in messages.indices) {
        val m = messages[idx]
        val contentLen = m.content.length
        totalMessageContentChars += contentLen
        if (m.streaming) streamingMessageCount++
        messagesMetaHash = 31 * messagesMetaHash + m.id.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + m.seq.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + m.lastSeq.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + m.turnId.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + m.role.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + m.harness.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + m.stopReason.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + m.updatedAt.hashCode()
        messagesMetaHash = 31 * messagesMetaHash + contentLen
        messagesMetaHash = 31 * messagesMetaHash + m.attachments.size
        messagesMetaHash = 31 * messagesMetaHash + m.annotations.size
        messagesMetaHash = 31 * messagesMetaHash + (if (m.steered) 1 else 0) + (if (m.streaming) 2 else 0)
        if (m.streaming || idx >= msgTailStart) {
            tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + idx
            tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + m.id.hashCode()
            tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + fastStringHash(m.content)
            tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + m.timestamp.hashCode()
            tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + m.lastSeq.hashCode()
            tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + m.updatedAt.hashCode()
            if (m.attachments.isNotEmpty()) {
                tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + m.attachments.hashCode()
            }
            if (m.annotations.isNotEmpty()) {
                tailAndStreamingMessageHash = 31 * tailAndStreamingMessageHash + m.annotations.hashCode()
            }
        }
    }
    val firstMsg = messages.firstOrNull()
    val firstMessageMetaHash = if (firstMsg == null) {
        0
    } else {
        var h = firstMsg.id.hashCode()
        h = 31 * h + firstMsg.seq.hashCode()
        h = 31 * h + firstMsg.turnId.hashCode()
        h = 31 * h + firstMsg.role.hashCode()
        h = 31 * h + firstMsg.content.length
        h = 31 * h + (if (firstMsg.streaming) 1 else 0)
        h
    }
    val lastMsg = messages.lastOrNull()

    val thoughts = timeline.thoughts
    val thoughtTailStart = (thoughts.size - 2).coerceAtLeast(0)
    var uncompletedThoughtCount = 0
    var totalThoughtContentChars = 0L
    var thoughtsMetaHash = 1
    var tailAndActiveThoughtHash = 1
    for (idx in thoughts.indices) {
        val tb = thoughts[idx]
        val contentLen = tb.content.length
        totalThoughtContentChars += contentLen
        if (!tb.completed) uncompletedThoughtCount++
        thoughtsMetaHash = 31 * thoughtsMetaHash + tb.thoughtId.hashCode()
        thoughtsMetaHash = 31 * thoughtsMetaHash + tb.seq.hashCode()
        thoughtsMetaHash = 31 * thoughtsMetaHash + tb.lastSeq.hashCode()
        thoughtsMetaHash = 31 * thoughtsMetaHash + tb.turnId.hashCode()
        thoughtsMetaHash = 31 * thoughtsMetaHash + contentLen
        thoughtsMetaHash = 31 * thoughtsMetaHash + tb.durationMs.hashCode()
        thoughtsMetaHash = 31 * thoughtsMetaHash + (if (tb.completed) 1 else 0)
        if (!tb.completed || idx >= thoughtTailStart) {
            tailAndActiveThoughtHash = 31 * tailAndActiveThoughtHash + idx
            tailAndActiveThoughtHash = 31 * tailAndActiveThoughtHash + tb.thoughtId.hashCode()
            tailAndActiveThoughtHash = 31 * tailAndActiveThoughtHash + fastStringHash(tb.content)
            tailAndActiveThoughtHash = 31 * tailAndActiveThoughtHash + tb.timestamp.hashCode()
        }
    }
    val lastThought = thoughts.lastOrNull()

    val toolCalls = timeline.toolCalls
    val toolTailStart = (toolCalls.size - 2).coerceAtLeast(0)
    var activeToolCount = 0
    var toolsMetaHash = 1
    var tailAndActiveToolHash = 1
    for (idx in toolCalls.indices) {
        val tc = toolCalls[idx]
        val active = isToolCallActive(tc.status)
        if (active) activeToolCount++
        toolsMetaHash = 31 * toolsMetaHash + tc.toolCallId.hashCode()
        toolsMetaHash = 31 * toolsMetaHash + tc.seq.hashCode()
        toolsMetaHash = 31 * toolsMetaHash + tc.lastSeq.hashCode()
        toolsMetaHash = 31 * toolsMetaHash + tc.turnId.hashCode()
        toolsMetaHash = 31 * toolsMetaHash + tc.name.hashCode()
        toolsMetaHash = 31 * toolsMetaHash + tc.kind.hashCode()
        toolsMetaHash = 31 * toolsMetaHash + tc.status.hashCode()
        toolsMetaHash = 31 * toolsMetaHash + tc.output.length
        toolsMetaHash = 31 * toolsMetaHash + tc.locations.size
        toolsMetaHash = 31 * toolsMetaHash + tc.additions
        toolsMetaHash = 31 * toolsMetaHash + tc.deletions
        toolsMetaHash = 31 * toolsMetaHash + tc.updatedAt.hashCode()
        if (active || idx >= toolTailStart) {
            tailAndActiveToolHash = 31 * tailAndActiveToolHash + idx
            tailAndActiveToolHash = 31 * tailAndActiveToolHash + fastStringHash(tc.output)
        }
    }
    val lastTool = toolCalls.lastOrNull()

    val workLogs = timeline.workLog
    val workLogTailStart = (workLogs.size - 2).coerceAtLeast(0)
    var activeWorkLogCount = 0
    var workLogsMetaHash = 1
    var tailAndActiveWorkLogHash = 1
    for (idx in workLogs.indices) {
        val wl = workLogs[idx]
        val active = isToolCallActive(wl.status)
        if (active) activeWorkLogCount++
        workLogsMetaHash = 31 * workLogsMetaHash + wl.entryId.hashCode()
        workLogsMetaHash = 31 * workLogsMetaHash + wl.turnId.hashCode()
        workLogsMetaHash = 31 * workLogsMetaHash + wl.seq.hashCode()
        workLogsMetaHash = 31 * workLogsMetaHash + wl.kind.hashCode()
        workLogsMetaHash = 31 * workLogsMetaHash + wl.status.hashCode()
        workLogsMetaHash = 31 * workLogsMetaHash + wl.title.length
        workLogsMetaHash = 31 * workLogsMetaHash + wl.summary.length
        workLogsMetaHash = 31 * workLogsMetaHash + wl.filePaths.size
        workLogsMetaHash = 31 * workLogsMetaHash + wl.additions
        workLogsMetaHash = 31 * workLogsMetaHash + wl.deletions
        val wlSub = wl.subagent
        val wlSubHash = if (wlSub != null) hashSubagentRunMeta(wlSub) else 0
        workLogsMetaHash = 31 * workLogsMetaHash + wlSubHash
        if (active || idx >= workLogTailStart) {
            tailAndActiveWorkLogHash = 31 * tailAndActiveWorkLogHash + idx
            tailAndActiveWorkLogHash = 31 * tailAndActiveWorkLogHash + wl.title.hashCode()
            tailAndActiveWorkLogHash = 31 * tailAndActiveWorkLogHash + wl.summary.hashCode()
            tailAndActiveWorkLogHash = 31 * tailAndActiveWorkLogHash + wlSubHash
        }
    }

    val actSummary = timeline.activitySummary
    var activitySummaryItemsMetaHash = 1
    var activitySummaryTailAndActiveHash = 1
    if (actSummary != null) {
        val actItems = actSummary.items
        val actTailStart = (actItems.size - 2).coerceAtLeast(0)
        for (idx in actItems.indices) {
            val item = actItems[idx]
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.id.hashCode()
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.turnId.hashCode()
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.seq.hashCode()
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.category.hashCode()
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.status.hashCode()
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + (if (item.active) 1 else 0)
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.title.length
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.summary.length
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.output.length
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.additions
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.deletions
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.durationMs.hashCode()
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.filePaths.size
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + item.updatedAt.hashCode()
            val itemCollab = item.collab
            val itemCollabHash = if (itemCollab != null) hashSubagentCollab(itemCollab) else 0
            activitySummaryItemsMetaHash = 31 * activitySummaryItemsMetaHash + itemCollabHash
            if (item.active || idx >= actTailStart) {
                activitySummaryTailAndActiveHash = 31 * activitySummaryTailAndActiveHash + idx
                activitySummaryTailAndActiveHash = 31 * activitySummaryTailAndActiveHash + item.title.hashCode()
                activitySummaryTailAndActiveHash = 31 * activitySummaryTailAndActiveHash + item.summary.hashCode()
                activitySummaryTailAndActiveHash = 31 * activitySummaryTailAndActiveHash + item.command.hashCode()
                activitySummaryTailAndActiveHash = 31 * activitySummaryTailAndActiveHash + fastStringHash(item.output)
                activitySummaryTailAndActiveHash = 31 * activitySummaryTailAndActiveHash + itemCollabHash
            }
        }
    }

    var optimisticHash = 1
    for (opt in timeline.optimistic) {
        optimisticHash = 31 * optimisticHash + opt.clientMsgId.hashCode()
        optimisticHash = 31 * optimisticHash + opt.kind.hashCode()
        optimisticHash = 31 * optimisticHash + fastStringHash(opt.text)
        optimisticHash = 31 * optimisticHash + opt.attachments.size
        optimisticHash = 31 * optimisticHash + opt.annotations.size
        optimisticHash = 31 * optimisticHash + (if (opt.deliveryFailed) 1 else 0)
    }

    var completedTurnsCount = 0
    var turnsHashXor = 0L
    var turnsHashSum = 0L
    for ((tid, ts) in timeline.turns) {
        if (ts.completed) completedTurnsCount++
        var entryHash = tid.hashCode().toLong()
        entryHash = 31L * entryHash + ts.turnId.hashCode()
        entryHash = 31L * entryHash + ts.stopReason.hashCode()
        entryHash = 31L * entryHash + ts.durationMs
        entryHash = 31L * entryHash + (if (ts.completed) 1L else 0L)
        entryHash = 31L * entryHash + ts.startedAt.hashCode()
        entryHash = 31L * entryHash + ts.firstTokenAt.hashCode()
        entryHash = 31L * entryHash + ts.lastTokenAt.hashCode()
        entryHash = 31L * entryHash + ts.activeStreamMs
        entryHash = 31L * entryHash + ts.streamedTokenUnits
        entryHash = 31L * entryHash + ts.estimatedOutputTokens
        entryHash = 31L * entryHash + ts.liveTokensPerSec.toBits()
        entryHash = 31L * entryHash + ts.model.hashCode()
        entryHash = 31L * entryHash + ts.completedSeq
        val u = ts.usage
        if (u != null) {
            entryHash = 31L * entryHash + 1L
            entryHash = 31L * entryHash + u.inputTokens
            entryHash = 31L * entryHash + u.outputTokens
            entryHash = 31L * entryHash + u.reasoningTokens
            entryHash = 31L * entryHash + u.cachedTokens
            entryHash = 31L * entryHash + u.cacheWriteTokens
            entryHash = 31L * entryHash + u.costUsd.toBits()
            entryHash = 31L * entryHash + u.costSource.hashCode()
            entryHash = 31L * entryHash + u.contextTokens
            entryHash = 31L * entryHash + u.contextWindow
        }
        turnsHashXor = turnsHashXor xor entryHash
        turnsHashSum += entryHash
    }

    val peerMessages = timeline.peerMessages
    val peerTailStart = (peerMessages.size - 2).coerceAtLeast(0)
    var peerMessagesMetaHash = 1
    var tailPeerMessagesHash = 1
    for (idx in peerMessages.indices) {
        val pm = peerMessages[idx]
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.id.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.deliveredSeq.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.kind.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.replyToId.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.fromSessionId.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.toSessionId.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.toTitle.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.toHarness.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.toBranch.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.body.length
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.artifacts.size
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.hopDepth
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + pm.createdAt.hashCode()
        peerMessagesMetaHash = 31 * peerMessagesMetaHash + (pm.readAt?.hashCode() ?: 0)
        if (idx >= peerTailStart) {
            tailPeerMessagesHash = 31 * tailPeerMessagesHash + idx
            tailPeerMessagesHash = 31 * tailPeerMessagesHash + fastStringHash(pm.body)
            tailPeerMessagesHash = 31 * tailPeerMessagesHash + pm.fromTitle.hashCode()
            tailPeerMessagesHash = 31 * tailPeerMessagesHash + pm.fromHarness.hashCode()
            tailPeerMessagesHash = 31 * tailPeerMessagesHash + pm.fromBranch.hashCode()
        }
    }

    val errPayload = timeline.lastError
    val lastErrorKey = if (errPayload != null) {
        "${errPayload.recoverable}:${errPayload.error.code}:${errPayload.error.errorCode}:${errPayload.error.message}"
    } else {
        ""
    }

    return TimelineContentFingerprint(
        timelineSessionId = timeline.sessionId,
        messageCount = msgCount,
        streamingMessageCount = streamingMessageCount,
        totalMessageContentChars = totalMessageContentChars,
        firstMessageMetaHash = firstMessageMetaHash,
        lastMessageKey = lastMsg?.id.orEmpty().ifBlank { lastMsg?.seq?.toString().orEmpty() },
        lastMessageSeq = lastMsg?.seq ?: 0L,
        lastMessageLen = lastMsg?.content?.length ?: 0,
        lastMessageStreaming = lastMsg?.streaming == true,
        lastMessageContentHash = lastMsg?.let { fastStringHash(it.content) } ?: 0,
        messagesMetaHash = messagesMetaHash,
        tailAndStreamingMessageHash = tailAndStreamingMessageHash,
        thoughtCount = thoughts.size,
        uncompletedThoughtCount = uncompletedThoughtCount,
        totalThoughtContentChars = totalThoughtContentChars,
        lastThoughtLen = lastThought?.content?.length ?: 0,
        lastThoughtCompleted = lastThought?.completed == true,
        thoughtsMetaHash = thoughtsMetaHash,
        tailAndActiveThoughtHash = tailAndActiveThoughtHash,
        toolCount = toolCalls.size,
        activeToolCount = activeToolCount,
        lastToolStatus = lastTool?.status.orEmpty(),
        toolsMetaHash = toolsMetaHash,
        tailAndActiveToolHash = tailAndActiveToolHash,
        workLogCount = workLogs.size,
        activeWorkLogCount = activeWorkLogCount,
        workLogsMetaHash = workLogsMetaHash,
        tailAndActiveWorkLogHash = tailAndActiveWorkLogHash,
        hasActivitySummary = actSummary != null,
        activitySummaryCommandCount = actSummary?.commandCount ?: 0,
        activitySummaryToolCount = actSummary?.toolCount ?: 0,
        activitySummaryEditedFileCount = actSummary?.editedFileCount ?: 0,
        activitySummarySubagentCount = actSummary?.subagentCount ?: 0,
        activitySummaryTotal = actSummary?.totalCount ?: 0,
        activitySummaryActive = actSummary?.activeCount ?: 0,
        activitySummaryActiveCommandCount = actSummary?.activeCommandCount ?: 0,
        activitySummaryFailedCount = actSummary?.failedCount ?: 0,
        activitySummaryEditedFilesCount = actSummary?.editedFiles?.size ?: 0,
        activitySummaryItemsCount = actSummary?.items?.size ?: 0,
        activitySummaryItemsMetaHash = activitySummaryItemsMetaHash,
        activitySummaryTailAndActiveHash = activitySummaryTailAndActiveHash,
        optimisticCount = timeline.optimistic.size,
        optimisticHash = optimisticHash,
        turnsCount = timeline.turns.size,
        completedTurnsCount = completedTurnsCount,
        turnsHashXor = turnsHashXor,
        turnsHashSum = turnsHashSum,
        lastErrorKey = lastErrorKey,
        peerMessagesCount = peerMessages.size,
        lastPeerMessageId = peerMessages.lastOrNull()?.id.orEmpty(),
        peerMessagesMetaHash = peerMessagesMetaHash,
        tailPeerMessagesHash = tailPeerMessagesHash,
    )
}

@Composable
private fun rememberTimelineContentFingerprint(timeline: SessionTimeline?): TimelineContentFingerprint? {
    val holder = remember {
        object {
            var lastTimeline: SessionTimeline? = null
            var lastFingerprint: TimelineContentFingerprint? = null
        }
    }
    if (timeline == null) {
        holder.lastTimeline = null
        holder.lastFingerprint = null
        return null
    }
    if (holder.lastTimeline === timeline && holder.lastFingerprint != null) {
        return holder.lastFingerprint
    }
    val fp = computeTimelineContentFingerprint(timeline)
    holder.lastTimeline = timeline
    holder.lastFingerprint = fp
    return fp
}

internal fun computeTimelineDiffSummary(diff: DiffUpdatedPayload?): TimelineDiffSummary? {
    if (diff == null || diff.files.isEmpty()) return null
    val addTotal = diff.files.sumOf { it.additions.coerceAtLeast(0) }
        .takeIf { it > 0 } ?: diff.totalAdditions
    val delTotal = diff.files.sumOf { it.deletions.coerceAtLeast(0) }
        .takeIf { it > 0 } ?: diff.totalDeletions
    return TimelineDiffSummary(
        filesCount = diff.files.size,
        additions = addTotal,
        deletions = delTotal,
    )
}

internal fun resolveCachedInterleavedTimelineItems(
    timeline: SessionTimeline,
    sessionId: String,
    sessionHarness: String,
    diff: DiffUpdatedPayload? = null,
    diffSummary: TimelineDiffSummary? = computeTimelineDiffSummary(diff),
    isSessionRunning: Boolean = false,
    scopedPeerSessions: List<Session> = emptyList(),
    scopedPeerPresences: Map<String, PeerPresence> = emptyMap(),
    peerSessionSummaries: List<ScopedPeerSessionSummary> = emptyList(),
    peerPresenceSummaries: List<ScopedPeerPresenceSummary> = emptyList(),
    peerFallbackLabel: String = "",
    precomputedContentFingerprint: TimelineContentFingerprint? = null,
    isGitProject: Boolean = true,
): List<TimelineDisplayItem> {
    val effectiveDiff = if (isGitProject) diff else null
    val effectiveDiffSummary = if (isGitProject) diffSummary else null
    val outerKey = TimelineProjectionOuterKey(
        sessionId = sessionId,
        sessionHarness = sessionHarness,
        isSessionRunning = isSessionRunning,
        peerFallbackLabel = peerFallbackLabel,
        diffSummary = effectiveDiffSummary,
        peerSessionSummaries = peerSessionSummaries,
        peerPresenceSummaries = peerPresenceSummaries,
        isGitProject = isGitProject,
    )
    val cached = if (sessionId.isNotBlank()) timelineProjectionCache.get(sessionId) else null
    if (cached != null && cached.timeline === timeline && cached.outerKey == outerKey) {
        return cached.items
    }
    val contentFingerprint = precomputedContentFingerprint ?: computeTimelineContentFingerprint(timeline)
    val fingerprint = TimelineProjectionFingerprint(
        outerKey = outerKey,
        contentFingerprint = contentFingerprint,
    )
    if (cached != null && cached.fingerprint == fingerprint) {
        return cached.items
    }
    val built = buildInterleavedTimelineItems(
        timeline = timeline,
        sessionHarness = sessionHarness,
        diff = effectiveDiff,
        isSessionRunning = isSessionRunning,
        peerPresences = scopedPeerPresences,
        sessions = scopedPeerSessions,
        peerFallbackLabel = peerFallbackLabel,
        isGitProject = isGitProject,
    )
    if (sessionId.isNotBlank()) {
        timelineProjectionCache.put(
            sessionId,
            TimelineProjectionCacheEntry(
                outerKey = outerKey,
                fingerprint = fingerprint,
                timeline = timeline,
                items = built,
            ),
        )
    }
    return built
}

internal fun locateSubagentBlockInTimeline(
    items: List<TimelineDisplayItem>,
    target: ActiveSubagentItem,
): Pair<Int, String>? {
    val wantSourceId = target.sourceItemId.trim()
    val wantChildId = target.childSessionId.trim()
    if (wantSourceId.isNotEmpty()) {
        for (idx in items.lastIndex downTo 0) {
            val block = items[idx] as? TimelineDisplayItem.AssistantTurnBlock ?: continue
            val match = block.activitySummary.items.firstOrNull { it.id == wantSourceId }
            if (match != null) return idx to match.id
        }
    }
    if (wantChildId.isNotEmpty()) {
        for (idx in items.lastIndex downTo 0) {
            val block = items[idx] as? TimelineDisplayItem.AssistantTurnBlock ?: continue
            val match = block.activitySummary.items.lastOrNull {
                it.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT &&
                    it.collab?.childSessionId?.trim() == wantChildId
            }
            if (match != null) return idx to match.id
        }
    }
    return null
}

internal fun normalizeTurnStopReason(vararg rawReasons: String?): String {
    for (raw in rawReasons) {
        val norm = raw?.trim()?.lowercase().orEmpty()
        if (norm.isEmpty()) continue
        when (norm) {
            "cancelled", "canceled", "aborted", "interrupted", "user_cancelled", "user_canceled" -> return "cancelled"
            "max_tokens", "length", "max_output_tokens", "token_limit" -> return "max_tokens"
            "error", "failed", "failure" -> return "error"
            "end_turn", "stop", "completed", "complete", "done", "normal", "tool_use", "tool_calls" -> continue
        }
    }
    return ""
}

internal fun formatGroupedInt(value: Int): String {
    val absStr = kotlin.math.abs(value.toLong()).toString()
    if (absStr.length <= 3) return if (value < 0) "-$absStr" else absStr
    val sb = StringBuilder(absStr.length + absStr.length / 3 + 1)
    if (value < 0) sb.append('-')
    val rem = absStr.length % 3
    for (i in absStr.indices) {
        if (i > 0 && (i - rem) % 3 == 0) sb.append(',')
        sb.append(absStr[i])
    }
    return sb.toString()
}

internal fun resolveThoughtStatusLabel(
    isThinkingActive: Boolean,
    liveElapsedMs: Long,
    totalThoughtMs: Long,
    localeTag: String,
): String = if (isThinkingActive) {
    val baseRunning = SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_thought_running)
    if (liveElapsedMs >= 100L) {
        "${baseRunning.trimEnd('…', '.')} ${formatThinkingElapsed(liveElapsedMs)}"
    } else {
        baseRunning
    }
} else if (totalThoughtMs > 0L) {
    SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_thought_title, formatThinkingElapsed(totalThoughtMs))
} else {
    SkeinStringCatalog.resolve(localeTag, SkeinStr.timeline_thought_bare)
}

private fun buildFileLinkFromAttachment(
    path: String,
    startLine: Int = 0,
    endLine: Int = 0,
    context: MarkdownLinkContext,
): ParsedFileLink {
    val clean = path.trim().replace('\\', '/').removePrefix("./")
    val fileName = clean.substringAfterLast('/').ifBlank { clean }
    val matchedDiff = context.diffFiles.firstOrNull {
        it.path.replace('\\', '/').removePrefix("./").equals(clean, ignoreCase = true)
    }
    val matchedWorktree = context.worktreeFiles.firstOrNull {
        it.replace('\\', '/').removePrefix("./").equals(clean, ignoreCase = true)
    }
    return ParsedFileLink(
        rawUrl = clean,
        decodedPath = clean,
        relativePath = clean,
        fileName = fileName,
        displayPath = clean,
        lineStart = startLine.takeIf { it > 0 },
        lineEnd = endLine.takeIf { it > 0 && it >= startLine },
        matchedDiffFile = matchedDiff,
        matchedWorktreePath = matchedWorktree,
    )
}

private data class ActiveOutlineState(
    val itemIndex: Int,
    val headings: List<OutlineHeadingDto>,
)

@Immutable
internal data class TimelineLazyRow(
    val key: String,
    val contentType: String,
    val logicalItemIndex: Int,
    val item: TimelineDisplayItem,
    val slice: MarkdownVirtualSlice? = null,
    val segmentedDocument: MarkdownSegmentedDocument? = null,
    val sliceIndex: Int = 0,
    val sliceCount: Int = 1,
    val topGapDp: Int = 16,
) {
    val isFirstSlice: Boolean
        get() = sliceIndex == 0

    val isLastSlice: Boolean
        get() = sliceIndex == sliceCount - 1

    val isMiddleSlice: Boolean
        get() = sliceCount > 1 && sliceIndex > 0 && sliceIndex < sliceCount - 1
}

@Immutable
internal data class VirtualizedTimelineProjection(
    val rows: List<TimelineLazyRow>,
    val firstRowIndexByLogicalItem: List<Int>,
    val hasPendingColdSegments: Boolean = false,
) {
    fun firstRowIndexForLogicalItem(logicalItemIndex: Int): Int {
        if (logicalItemIndex < 0 || logicalItemIndex >= firstRowIndexByLogicalItem.size) return -1
        return firstRowIndexByLogicalItem[logicalItemIndex]
    }
}

internal fun buildVirtualizedTimelineProjection(
    items: List<TimelineDisplayItem>,
    hasImageLoader: Boolean,
    streamingSegments: Map<StreamingMarkdownSegmentKey, MarkdownSegmentedDocument> = emptyMap(),
): VirtualizedTimelineProjection {
    if (items.isEmpty()) {
        return VirtualizedTimelineProjection(
            rows = emptyList(),
            firstRowIndexByLogicalItem = emptyList(),
            hasPendingColdSegments = false,
        )
    }
    val rows = ArrayList<TimelineLazyRow>(items.size + 8)
    val firstRowIndices = ArrayList<Int>(items.size)
    val seenKeys = HashSet<String>(items.size * 2 + 16)
    seenKeys.add(TIMELINE_BOTTOM_ANCHOR_KEY)
    seenKeys.add("hydrating-timeline")
    seenKeys.add("empty-timeline")
    seenKeys.add("hydrating-older-history")
    seenKeys.add("legacy-empty")
    fun uniqueRowKey(baseKey: String, startSuffix: Int = 0): String {
        val clean = baseKey.ifBlank { "tl-row" }
        if (seenKeys.add(clean)) return clean
        var dup = startSuffix
        var candidate = "$clean#$dup"
        while (!seenKeys.add(candidate)) {
            dup++
            candidate = "$clean#$dup"
        }
        return candidate
    }
    val eagerTailStart = (items.size - 3).coerceAtLeast(0)
    var coldCharsBudget = COLD_SYNC_SEGMENT_BUDGET_CHARS
    var hasPendingCold = false

    for (logicalIdx in items.indices) {
        val item = items[logicalIdx]
        firstRowIndices.add(rows.size)
        if (item is TimelineDisplayItem.AssistantTurnBlock) {
            val content = item.message?.content.orEmpty()
            if (content.length > LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS) {
                val cacheKey = markdownSegmentCacheKeyOf(
                    content = content,
                    isStreaming = item.isStreaming,
                    hasImageLoader = hasImageLoader,
                )
                val streamKey = StreamingMarkdownSegmentKey(
                    itemKey = item.key,
                    contentLength = content.length,
                    contentHash = cacheKey.contentHash,
                    hasImageLoader = hasImageLoader,
                )
                val cached = if (shouldCacheTimelineMarkdownSegment(item.isStreaming)) {
                    markdownSegmentCache.get(cacheKey)
                } else {
                    null
                }
                val streamed = if (item.isStreaming) streamingSegments[streamKey] else null
                if (item.isStreaming && streamed == null) {
                    hasPendingCold = true
                }
                val segmented: MarkdownSegmentedDocument? = when {
                    cached != null -> cached
                    streamed != null -> streamed
                    item.isStreaming -> buildPreviewSegmentedDocument(
                        markdown = content,
                        showInlineGallery = true,
                        hasImageLoader = hasImageLoader,
                        forceWindow = true,
                    )
                    content.length <= coldCharsBudget -> {
                        coldCharsBudget -= content.length
                        segmentMarkdownForTimeline(
                            markdown = content,
                            isStreaming = item.isStreaming,
                            showInlineGallery = true,
                            hasImageLoader = hasImageLoader,
                        ).also { computed ->
                            if (shouldCacheTimelineMarkdownSegment(item.isStreaming)) {
                                markdownSegmentCache.put(cacheKey, computed)
                            }
                        }
                    }
                    logicalIdx >= eagerTailStart -> {
                        hasPendingCold = true
                        buildPreviewSegmentedDocument(
                            markdown = content,
                            showInlineGallery = true,
                            hasImageLoader = hasImageLoader,
                            forceWindow = true,
                        )
                    }
                    else -> {
                        hasPendingCold = true
                        null
                    }
                }
                if (segmented != null && segmented.slices.size > 1) {
                    val slices = segmented.slices
                    val count = slices.size
                    for (sIdx in slices.indices) {
                        val slice = slices[sIdx]
                        val rowKey = uniqueRowKey("${item.key}#ms:${slice.stableKeySuffix}", startSuffix = sIdx)
                        val rowContentType = when (sIdx) {
                            0 -> "assistant_turn_head"
                            count - 1 -> "assistant_turn_tail"
                            else -> "assistant_turn_body"
                        }
                        rows.add(
                            TimelineLazyRow(
                                key = rowKey,
                                contentType = rowContentType,
                                logicalItemIndex = logicalIdx,
                                item = item,
                                slice = slice,
                                segmentedDocument = segmented,
                                sliceIndex = sIdx,
                                sliceCount = count,
                                topGapDp = if (sIdx == 0) 16 else slice.topGapDp.coerceAtLeast(0),
                            ),
                        )
                    }
                    continue
                } else if (segmented != null && segmented.slices.size == 1) {
                    val rowKey = uniqueRowKey(item.key)
                    rows.add(
                        TimelineLazyRow(
                            key = rowKey,
                            contentType = "assistant_turn",
                            logicalItemIndex = logicalIdx,
                            item = item,
                            slice = segmented.slices[0],
                            segmentedDocument = segmented,
                            sliceIndex = 0,
                            sliceCount = 1,
                            topGapDp = 16,
                        ),
                    )
                    continue
                }
            }
        }
        val rowKey = uniqueRowKey(item.key)
        rows.add(
            TimelineLazyRow(
                key = rowKey,
                contentType = timelineDisplayItemContentType(item),
                logicalItemIndex = logicalIdx,
                item = item,
                slice = null,
                segmentedDocument = null,
                sliceIndex = 0,
                sliceCount = 1,
                topGapDp = 16,
            ),
        )
    }

    return VirtualizedTimelineProjection(
        rows = rows,
        firstRowIndexByLogicalItem = firstRowIndices,
        hasPendingColdSegments = hasPendingCold,
    )
}

internal fun collectUncachedMarkdownSegmentKeys(
    items: List<TimelineDisplayItem>,
    hasImageLoader: Boolean,
): List<MarkdownSegmentCacheKey> {
    val missing = ArrayList<MarkdownSegmentCacheKey>()
    for (item in items) {
        val block = item as? TimelineDisplayItem.AssistantTurnBlock ?: continue
        if (block.isStreaming || !shouldCacheTimelineMarkdownSegment(block.isStreaming)) continue
        val content = block.message?.content.orEmpty()
        if (content.length <= LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS) continue
        val key = markdownSegmentCacheKeyOf(
            content = content,
            isStreaming = false,
            hasImageLoader = hasImageLoader,
        )
        if (markdownSegmentCache.get(key) == null) {
            missing.add(key)
        }
    }
    return missing
}

private fun timelineMarkdownWarmSignature(
    items: List<TimelineDisplayItem>,
    hasImageLoader: Boolean,
    streamingSegments: Map<StreamingMarkdownSegmentKey, MarkdownSegmentedDocument>,
): List<Triple<String, Int, Int>> {
    val out = ArrayList<Triple<String, Int, Int>>()
    for (item in items) {
        val block = item as? TimelineDisplayItem.AssistantTurnBlock ?: continue
        val content = block.message?.content.orEmpty()
        if (content.length <= LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS) continue
        val hash = fastStringHash(content)
        if (block.isStreaming) {
            val streamKey = StreamingMarkdownSegmentKey(block.key, content.length, hash, hasImageLoader)
            if (streamingSegments[streamKey] == null) {
                out.add(Triple(block.key, content.length, hash))
            }
        } else if (markdownSegmentCache.get(markdownSegmentCacheKeyOf(content, false, hasImageLoader)) == null) {
            out.add(Triple(block.key, content.length, hash))
        }
    }
    return out
}

private fun hexDigitValue(c: Char): Int = when (c) {
    in '0'..'9' -> c - '0'
    in 'a'..'f' -> c - 'a' + 10
    in 'A'..'F' -> c - 'A' + 10
    else -> -1
}

private fun decodeAnchorPercentEncoding(raw: String): String {
    if (!raw.contains('%')) return raw
    return runCatching {
        val bytes = ByteArray(raw.length * 3)
        var byteLen = 0
        var i = 0
        while (i < raw.length) {
            val ch = raw[i]
            if (ch == '%' && i + 2 < raw.length) {
                val hi = hexDigitValue(raw[i + 1])
                val lo = hexDigitValue(raw[i + 2])
                if (hi >= 0 && lo >= 0) {
                    bytes[byteLen++] = ((hi shl 4) or lo).toByte()
                    i += 3
                    continue
                }
            }
            val encoded = ch.toString().encodeToByteArray()
            for (b in encoded) {
                bytes[byteLen++] = b
            }
            i++
        }
        bytes.decodeToString(0, byteLen)
    }.getOrDefault(raw)
}

internal fun normalizeAnchorSlug(raw: String): String =
    decodeAnchorPercentEncoding(raw.trim().removePrefix("#").trim()).lowercase()

private fun sliceHeadingMatchCount(
    slice: MarkdownVirtualSlice,
    primarySlug: String,
    secondarySlug: String,
): Int {
    if (slice.headingSlugs.isEmpty()) return 0
    var matches = 0
    for (candidate in slice.headingSlugs) {
        val norm = normalizeAnchorSlug(candidate)
        if (norm.isEmpty()) continue
        if (norm == primarySlug ||
            (secondarySlug.isNotEmpty() && norm == secondarySlug) ||
            (secondarySlug.isNotEmpty() && normalizeAnchorSlug(computeHeadingAnchorSlug(candidate)) == secondarySlug)
        ) {
            matches++
        }
    }
    return matches
}

private fun markdownTextContainsHeadingSlug(
    markdown: String,
    primarySlug: String,
    secondarySlug: String,
): Boolean {
    if (markdown.isBlank() || !markdown.contains('#')) return false
    var inFence = false
    var fenceChar = '`'
    var lineStart = 0
    val len = markdown.length
    while (lineStart <= len) {
        val nl = markdown.indexOf('\n', lineStart)
        val lineEnd = if (nl < 0) len else nl
        val line = markdown.substring(lineStart, lineEnd).trim()
        if (line.startsWith("```") || line.startsWith("~~~")) {
            val ch = line[0]
            if (!inFence) {
                inFence = true
                fenceChar = ch
            } else if (ch == fenceChar) {
                inFence = false
            }
        } else if (!inFence && line.startsWith('#')) {
            var hashes = 0
            while (hashes < line.length && hashes < 7 && line[hashes] == '#') {
                hashes++
            }
            if (hashes in 1..6 && hashes < line.length && line[hashes].isWhitespace()) {
                val headingTitle = line.substring(hashes).trim().trimEnd('#').trim()
                val slug = normalizeAnchorSlug(computeHeadingAnchorSlug(headingTitle))
                if (slug.isNotEmpty() && (slug == primarySlug || (secondarySlug.isNotEmpty() && slug == secondarySlug))) {
                    return true
                }
            }
        }
        if (nl < 0) break
        lineStart = nl + 1
    }
    return false
}

private fun timelineItemMarkdownBody(item: TimelineDisplayItem): String =
    when (item) {
        is TimelineDisplayItem.AssistantTurnBlock -> item.message?.content.orEmpty()
        is TimelineDisplayItem.SystemMessageItem -> item.message.content
        is TimelineDisplayItem.PeerMessageItem -> item.peerMessage.body
        else -> ""
    }

internal fun resolveLazyRowIndexForOutlineHeading(
    projection: VirtualizedTimelineProjection,
    logicalItemIdx: Int,
    heading: OutlineHeadingDto,
    sameTitleOccurrenceIdx: Int = 0,
): Int {
    val rows = projection.rows
    if (rows.isEmpty()) return -1
    val firstIdx = projection.firstRowIndexForLogicalItem(logicalItemIdx)
    if (firstIdx < 0) return 0
    val firstRow = rows[firstIdx]
    if (firstRow.sliceCount <= 1) return firstIdx

    val endExclusive = (firstIdx + firstRow.sliceCount).coerceAtMost(rows.size)
    val rawSlug = normalizeAnchorSlug(heading.slug)
    val titleSlug = normalizeAnchorSlug(computeHeadingAnchorSlug(heading.title))

    // Pass A: if heading.slug carries a distinct deduplicated suffix (e.g. "overview-1"), check exact match first.
    if (rawSlug.isNotEmpty() && rawSlug != titleSlug) {
        for (rIdx in firstIdx until endExclusive) {
            val sl = rows[rIdx].slice ?: continue
            if (sl.headingSlugs.any { normalizeAnchorSlug(it) == rawSlug }) {
                return rIdx
            }
        }
    }

    // Pass B: match normalized heading slug across slices, honoring duplicate heading occurrence ordinal.
    val primary = titleSlug.ifEmpty { rawSlug }
    if (primary.isNotEmpty()) {
        var seenMatches = 0
        var firstMatchRow = -1
        for (rIdx in firstIdx until endExclusive) {
            val sl = rows[rIdx].slice ?: continue
            val count = sliceHeadingMatchCount(sl, primary, rawSlug)
            if (count > 0) {
                if (firstMatchRow < 0) firstMatchRow = rIdx
                if (seenMatches + count > sameTitleOccurrenceIdx) {
                    return rIdx
                }
                seenMatches += count
            }
        }
        if (firstMatchRow >= 0) return firstMatchRow
    }

    return firstIdx
}

internal fun resolveLazyRowIndexForAnchorLink(
    rows: List<TimelineLazyRow>,
    rawSlug: String,
    preferredLogicalItemIdx: Int = -1,
): Int {
    if (rows.isEmpty()) return -1
    val directSlug = normalizeAnchorSlug(rawSlug)
    if (directSlug.isEmpty()) return -1
    val computedSlug = normalizeAnchorSlug(computeHeadingAnchorSlug(decodeAnchorPercentEncoding(rawSlug.removePrefix("#"))))

    // Support GitHub-style "-1", "-2" duplicate anchor suffix when slices store base slugs.
    val dashIdx = directSlug.lastIndexOf('-')
    val dupSuffixOrdinal = if (dashIdx > 0 && dashIdx < directSlug.lastIndex) {
        directSlug.substring(dashIdx + 1).toIntOrNull()?.takeIf { it > 0 }
    } else {
        null
    }
    val baseWithoutDupSuffix = if (dupSuffixOrdinal != null) directSlug.substring(0, dashIdx) else ""

    fun matchLogicalRange(startRowIdx: Int, endExclusive: Int): Int {
        val head = rows[startRowIdx]
        if (head.slice == null) {
            val body = timelineItemMarkdownBody(head.item)
            if (markdownTextContainsHeadingSlug(body, directSlug, computedSlug) ||
                (baseWithoutDupSuffix.isNotEmpty() && markdownTextContainsHeadingSlug(body, baseWithoutDupSuffix, ""))
            ) {
                return startRowIdx
            }
            return -1
        }
        for (rIdx in startRowIdx until endExclusive) {
            val sl = rows[rIdx].slice ?: continue
            if (sliceHeadingMatchCount(sl, directSlug, computedSlug) > 0) {
                return rIdx
            }
        }
        if (dupSuffixOrdinal != null && baseWithoutDupSuffix.isNotEmpty()) {
            var seen = 0
            var firstMatch = -1
            for (rIdx in startRowIdx until endExclusive) {
                val sl = rows[rIdx].slice ?: continue
                val c = sliceHeadingMatchCount(sl, baseWithoutDupSuffix, "")
                if (c > 0) {
                    if (firstMatch < 0) firstMatch = rIdx
                    if (seen + c > dupSuffixOrdinal) return rIdx
                    seen += c
                }
            }
            if (firstMatch >= 0) return firstMatch
        }
        return -1
    }

    // Build contiguous [start, end) row spans per logical item.
    val spans = ArrayList<IntRange>()
    var idx = 0
    while (idx < rows.size) {
        val logical = rows[idx].logicalItemIndex
        var end = idx + 1
        while (end < rows.size && rows[end].logicalItemIndex == logical) {
            end++
        }
        spans.add(idx until end)
        idx = end
    }

    if (preferredLogicalItemIdx >= 0) {
        val prefSpan = spans.firstOrNull { rows[it.first].logicalItemIndex == preferredLogicalItemIdx }
        if (prefSpan != null) {
            val hit = matchLogicalRange(prefSpan.first, prefSpan.last + 1)
            if (hit >= 0) return hit
        }
    }

    for (sIdx in spans.lastIndex downTo 0) {
        val span = spans[sIdx]
        if (rows[span.first].logicalItemIndex == preferredLogicalItemIdx) continue
        val hit = matchLogicalRange(span.first, span.last + 1)
        if (hit >= 0) return hit
    }
    return -1
}

internal const val MAX_SAVEABLE_COMPOSER_CHARS: Int = 32_768

internal fun boundedTextFieldValueSaver(
    maxChars: Int = MAX_SAVEABLE_COMPOSER_CHARS,
): Saver<TextFieldValue, Any> = listSaver(
    save = { value ->
        if (value.text.length <= maxChars) {
            listOf(value.text, value.selection.start, value.selection.end)
        } else {
            // Omit oversized text (>32 KiB) from Android's 1 MB Binder savedInstanceState
            // to prevent TransactionTooLargeException; ViewModel sessionDrafts retains full text in RAM.
            listOf("", 0, 0)
        }
    },
    restore = { saved ->
        val text = (saved.getOrNull(0) as? String).orEmpty()
        val start = ((saved.getOrNull(1) as? Int) ?: text.length).coerceIn(0, text.length)
        val end = ((saved.getOrNull(2) as? Int) ?: start).coerceIn(0, text.length)
        TextFieldValue(text = text, selection = TextRange(start, end))
    },
)

@Stable
internal class ThreadSessionUiState {
    val expandedThoughts = mutableStateMapOf<String, Boolean>()
    val expandedTools = mutableStateMapOf<String, Boolean>()
    val expandedActivityItems = mutableStateMapOf<String, Boolean>()
    val expandedPeerKeys = mutableStateMapOf<String, Boolean>()
    val expandedTurnMetrics = mutableStateMapOf<String, Boolean>()
    var subagentsTrayExpanded by mutableStateOf(false)
    val diffCollapsedFiles = mutableStateMapOf<String, Boolean>()
    val questionDrafts = mutableStateMapOf<String, QuestionDraftState>()

    companion object {
        internal const val MAX_SAVED_BOOL_MAP_KEYS: Int = 64
        internal const val MAX_SAVED_QUESTION_DRAFTS: Int = 16
        internal const val MAX_SAVED_QUESTION_OTHER_CHARS: Int = 4_096

        private fun encodeBoolMap(map: Map<String, Boolean>): List<String> =
            map.entries
                .filter { it.value }
                .map { it.key }
                .takeLast(MAX_SAVED_BOOL_MAP_KEYS)

        private fun encodeQuestionDrafts(map: Map<String, QuestionDraftState>): List<Any> {
            val boundedEntries = map.entries.toList().takeLast(MAX_SAVED_QUESTION_DRAFTS)
            val out = ArrayList<Any>(boundedEntries.size * 4)
            boundedEntries.forEach { (approvalId, draft) ->
                out.add(approvalId)
                out.add(draft.stepIndex)
                val selFlat = ArrayList<String>()
                draft.selectedByQuestion.forEach { (qid, ids) ->
                    if (ids.isNotEmpty()) {
                        selFlat.add(qid)
                        selFlat.add(ids.joinToString("\u001F"))
                    }
                }
                out.add(selFlat)
                val otherFlat = ArrayList<String>()
                draft.otherByQuestion.forEach { (qid, txt) ->
                    if (txt.isNotEmpty()) {
                        otherFlat.add(qid)
                        otherFlat.add(txt.take(MAX_SAVED_QUESTION_OTHER_CHARS))
                    }
                }
                out.add(otherFlat)
            }
            return out
        }

        val Saver = listSaver<ThreadSessionUiState, Any>(
            save = { s ->
                listOf(
                    encodeBoolMap(s.expandedThoughts),
                    encodeBoolMap(s.expandedTools),
                    encodeBoolMap(s.expandedActivityItems),
                    encodeBoolMap(s.expandedPeerKeys),
                    encodeBoolMap(s.expandedTurnMetrics),
                    s.subagentsTrayExpanded,
                    encodeBoolMap(s.diffCollapsedFiles),
                    encodeQuestionDrafts(s.questionDrafts),
                )
            },
            restore = { saved ->
                ThreadSessionUiState().apply {
                    @Suppress("UNCHECKED_CAST")
                    (saved.getOrNull(0) as? List<String>)?.forEach { expandedThoughts[it] = true }
                    @Suppress("UNCHECKED_CAST")
                    (saved.getOrNull(1) as? List<String>)?.forEach { expandedTools[it] = true }
                    @Suppress("UNCHECKED_CAST")
                    (saved.getOrNull(2) as? List<String>)?.forEach { expandedActivityItems[it] = true }
                    @Suppress("UNCHECKED_CAST")
                    (saved.getOrNull(3) as? List<String>)?.forEach { expandedPeerKeys[it] = true }
                    @Suppress("UNCHECKED_CAST")
                    (saved.getOrNull(4) as? List<String>)?.forEach { expandedTurnMetrics[it] = true }
                    subagentsTrayExpanded = (saved.getOrNull(5) as? Boolean) ?: false
                    @Suppress("UNCHECKED_CAST")
                    (saved.getOrNull(6) as? List<String>)?.forEach { diffCollapsedFiles[it] = true }
                    val draftsRaw = saved.getOrNull(7) as? List<*>
                    if (draftsRaw != null) {
                        var i = 0
                        while (i + 3 < draftsRaw.size) {
                            val approvalId = draftsRaw[i] as? String ?: break
                            val step = draftsRaw[i + 1] as? Int ?: 0
                            @Suppress("UNCHECKED_CAST")
                            val selFlat = draftsRaw[i + 2] as? List<String> ?: emptyList()
                            @Suppress("UNCHECKED_CAST")
                            val otherFlat = draftsRaw[i + 3] as? List<String> ?: emptyList()
                            val selMap = linkedMapOf<String, Set<String>>()
                            var j = 0
                            while (j + 1 < selFlat.size) {
                                val ids = selFlat[j + 1].split('\u001F').filter { it.isNotEmpty() }.toSet()
                                if (ids.isNotEmpty()) selMap[selFlat[j]] = ids
                                j += 2
                            }
                            val otherMap = linkedMapOf<String, String>()
                            var k = 0
                            while (k + 1 < otherFlat.size) {
                                otherMap[otherFlat[k]] = otherFlat[k + 1]
                                k += 2
                            }
                            questionDrafts[approvalId] = QuestionDraftState(
                                initialStepIndex = step,
                                initialSelected = selMap,
                                initialOther = otherMap,
                            )
                            i += 4
                        }
                    }
                }
            },
        )
    }
}

// -----------------------------------------------------------------------------
// Primary Thread Workspace Screen (Cross-Slice Contract with 3A & 3C)
// -----------------------------------------------------------------------------

@Composable
fun ThreadWorkspaceScreen(
    sessionId: String?,
    uiState: SkeinUiState,
    actions: SkeinUiActions,
    onBack: () -> Unit,
    modifier: Modifier = Modifier,
    showBackButton: Boolean = true,
    showReviewTabs: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val reducedMotion = rememberReducedMotion()

    val session = remember(sessionId, uiState.sessions, uiState.archivedSessions) {
        if (sessionId.isNullOrBlank()) null
        else uiState.findSession(sessionId)
    }
    var lastRenderedDraft by remember { mutableStateOf(uiState.draftSession) }
    SideEffect {
        if (uiState.draftSession != null) {
            lastRenderedDraft = uiState.draftSession
        }
    }
    val draft = uiState.draftSession ?: lastRenderedDraft
    val isDraftMode = session == null

    // Hoisted session-scoped UI state (survives Chat <-> Diff/Files/Artifacts/Plan tab switches & rotation)
    val threadUiState = rememberSaveable(session?.id ?: "draft", saver = ThreadSessionUiState.Saver) {
        ThreadSessionUiState()
    }

    val resolvedProjectId = session?.projectId ?: draft?.projectId.orEmpty()
        .ifBlank { uiState.projects.firstOrNull()?.id.orEmpty() }
    val resolvedProject = uiState.projects.firstOrNull { it.id == resolvedProjectId }
    val projectName = resolvedProject?.name?.ifBlank { resolvedProjectId }.orEmpty()
    val isGitProject = resolvedProject?.isGit != false

    val preferredHostId = session?.hostId?.ifBlank { null }
        ?: draft?.hostId?.ifBlank { null }
        ?: resolvedProject?.hostId.orEmpty()
    val resolvedHostState = uiState.resolveHostState(preferredHostId)
    val resolvedHostId = resolvedHostState?.host?.id ?: preferredHostId
    val hostName = resolvedHostState?.host?.name?.ifBlank { resolvedHostId }.orEmpty()
    val visiblePanes = remember(isGitProject) {
        if (!isGitProject) {
            listOf(ThreadPane.CHAT, ThreadPane.ARTIFACTS, ThreadPane.PLAN)
        } else {
            listOf(ThreadPane.CHAT, ThreadPane.DIFF, ThreadPane.FILES, ThreadPane.ARTIFACTS, ThreadPane.PLAN)
        }
    }
    val fileSharer = rememberPlatformFileSharer()
    var previewArtifactPath by rememberSaveable(session?.id) { mutableStateOf<String?>(null) }
    var activeOutline by remember(session?.id) { mutableStateOf<ActiveOutlineState?>(null) }

    val projectWorktrees = uiState.worktrees[resolvedProjectId].orEmpty()
    val projectBranches = uiState.branches[resolvedProjectId].orEmpty()
    val projectSessions = remember(uiState.sessions, resolvedProjectId) {
        if (resolvedProjectId.isBlank()) uiState.sessions
        else uiState.sessions.filter { it.projectId == resolvedProjectId }
    }

    val currentWorktreeId = session?.worktreeId ?: draft?.worktreeId.orEmpty()
    val activeWorktree = remember(session, currentWorktreeId, projectWorktrees, uiState.worktrees) {
        if (session != null) uiState.worktreeForSession(session.id)
        else projectWorktrees.firstOrNull { it.id == currentWorktreeId }
            ?: projectWorktrees.firstOrNull { it.isMain }
    }
    val liveBranch = if (!isGitProject) {
        ""
    } else if (session == null && draft?.createWorktree == true && draft.branch.isNotBlank()) {
        draft.branch
    } else {
        activeWorktree?.branch?.ifBlank { activeWorktree.name }
            ?: draft?.branch.orEmpty().ifBlank { resolvedProject?.defaultBranch.orEmpty() }
    }
    val composerWorktreeBusy = if (!isGitProject) {
        false
    } else if (session != null) {
        uiState.worktreeMoveInFlight
    } else {
        draft?.isSubmitting == true && draft.createWorktree
    }
    val composerWorktreeCreating = if (!isGitProject) {
        false
    } else if (session != null) {
        uiState.worktreeMoveCreating
    } else {
        draft?.isSubmitting == true && draft.createWorktree
    }
    val composerWorktreeBusyBranch = if (!isGitProject) {
        ""
    } else if (session != null) {
        uiState.worktreeMoveTargetBranch
    } else {
        draft?.branch.orEmpty()
    }
    val sourceSnapshotBranch = if (isGitProject) session?.sourceContext?.branch.orEmpty() else ""
    val targetMergeBranch = if (isGitProject) {
        activeWorktree?.baseBranch?.ifBlank {
            resolvedProject?.defaultBranch.orEmpty().ifBlank { "main" }
        } ?: resolvedProject?.defaultBranch.orEmpty().ifBlank { "main" }
    } else {
        ""
    }

    // Pane & review navigation state (hoisted before link-context diff parsing so Chat pane skips patch FFI)
    var activePane by rememberSaveable(session?.id) { mutableStateOf(ThreadPane.CHAT) }
    var selectedDiffFile by rememberSaveable(session?.id) { mutableStateOf<String?>(null) }
    val effectivePane = if (showReviewTabs) {
        if (activePane in visiblePanes) activePane else ThreadPane.CHAT
    } else {
        ThreadPane.CHAT
    }

    val timeline = if (session != null) uiState.timelines[session.id] else null
    val sessionDiff = if (session != null && isGitProject) uiState.diffForSession(session.id) else null
    val effectiveWorktreeFiles = uiState.worktreeFiles[currentWorktreeId].orEmpty()
    val planSteps = if (session != null) uiState.plans[session.id].orEmpty() else emptyList()
    val uriHandler = LocalUriHandler.current
    var inspectedFileLink by remember(session?.id) { mutableStateOf<ParsedFileLink?>(null) }

    val rawDiffPatchForStats = sessionDiff?.takeIf { it.files.isEmpty() }?.patch.orEmpty()
    val rawDiffPatchStatsKey = remember(rawDiffPatchForStats) {
        if (rawDiffPatchForStats.isBlank()) null else patchStatsCacheKeyOf(rawDiffPatchForStats)
    }
    val cachedPatchStats = remember(rawDiffPatchStatsKey) {
        if (rawDiffPatchStatsKey == null) emptyList() else unifiedPatchStatsCache.get(rawDiffPatchStatsKey)
    }
    val isDiffPaneActive = effectivePane == ThreadPane.DIFF
    val parsedPatchStats by produceState<List<DiffFileStat>>(
        initialValue = cachedPatchStats.orEmpty(),
        key1 = rawDiffPatchStatsKey,
        key2 = isDiffPaneActive,
    ) {
        val patchKey = rawDiffPatchStatsKey
        if (patchKey == null || rawDiffPatchForStats.isBlank()) {
            value = emptyList()
            return@produceState
        }
        if (cachedPatchStats != null) {
            value = cachedPatchStats
            return@produceState
        }
        if (!isDiffPaneActive) {
            return@produceState
        }
        val parsed = withContext(Dispatchers.Default) {
            runCatching {
                actions.parseUnifiedPatch(rawDiffPatchForStats).map { entry ->
                    DiffFileStat(
                        path = entry.path.ifBlank { entry.newPath.ifBlank { entry.oldPath } },
                        oldPath = entry.oldPath,
                        status = entry.status,
                        additions = entry.additions,
                        deletions = entry.deletions,
                    )
                }
            }.getOrDefault(emptyList())
        }
        unifiedPatchStatsCache.put(patchKey, parsed)
        value = parsed
    }

    val markdownLinkContext = remember(
        activeWorktree?.path,
        resolvedProject?.rootPath,
        isGitProject,
        sessionDiff?.files,
        parsedPatchStats,
        effectiveWorktreeFiles,
    ) {
        val diffStats = when {
            !isGitProject || sessionDiff == null -> emptyList()
            sessionDiff.files.isNotEmpty() -> sessionDiff.files
            else -> parsedPatchStats
        }
        MarkdownLinkContext(
            worktreeRootPath = activeWorktree?.path.orEmpty(),
            projectRootPath = resolvedProject?.rootPath.orEmpty(),
            diffFiles = diffStats,
            worktreeFiles = effectiveWorktreeFiles,
        )
    }
    val anchorJumpCallbackRef = remember(session?.id) {
        mutableStateOf<((String, Int) -> Unit)?>(null)
    }
    val onMarkdownLinkClick: (MarkdownLinkTarget) -> Unit = remember(uriHandler, actions, session?.id, anchorJumpCallbackRef) {
        { target ->
            when (target) {
                is MarkdownLinkTarget.WebUrl -> {
                    runCatching { uriHandler.openUri(target.url) }
                }
                is MarkdownLinkTarget.DeepLink -> {
                    actions.onHandleDeepLink(target.url)
                }
                is MarkdownLinkTarget.FileLink -> {
                    inspectedFileLink = target.file
                }
                is MarkdownLinkTarget.AnchorLink -> {
                    anchorJumpCallbackRef.value?.invoke(target.slug, -1)
                }
            }
        }
    }
    val sessionOverlaps = if (session != null) uiState.overlapsForSession(session.id) else emptyList()
    val pendingApprovals = remember(session?.id, uiState.approvals) {
        if (session == null) emptyList()
        else uiState.approvals.filter { it.sessionId == session.id }
    }
    val pendingApproval = pendingApprovals.firstOrNull()
    val approvalRootPath = activeWorktree?.path?.ifBlank { resolvedProject?.rootPath.orEmpty() }.orEmpty()
    val approvalBoundaryKey = remember(pendingApproval, approvalRootPath) {
        pendingApproval?.let { req ->
            ApprovalBoundaryCacheKey(
                approvalId = req.approvalId,
                sessionId = req.sessionId,
                kind = req.kind,
                command = req.command,
                cwd = req.cwd,
                filePath = req.filePath,
                filePaths = req.filePaths,
                rootPath = approvalRootPath,
            )
        }
    }
    val cachedApprovalBoundary = remember(approvalBoundaryKey) {
        approvalBoundaryKey?.let { approvalBoundaryCache.get(it) }
    }
    val approvalBoundary by produceState(
        initialValue = cachedApprovalBoundary.orEmpty(),
        key1 = approvalBoundaryKey,
    ) {
        val req = pendingApproval
        val cacheKey = approvalBoundaryKey
        if (req == null || cacheKey == null) {
            value = ""
            return@produceState
        }
        if (cachedApprovalBoundary != null) {
            value = cachedApprovalBoundary
            return@produceState
        }
        val classified = withContext(Dispatchers.Default) {
            runCatching {
                LocalProtocolRules.classifyApprovalBoundary(req, approvalRootPath)
            }.getOrDefault("")
        }
        approvalBoundaryCache.put(cacheKey, classified)
        value = classified
    }

    val isHostSyncing = if (session != null) {
        uiState.isHostSyncingForSession(session.id)
    } else {
        uiState.isAnyHostSyncing
    }

    // Header search, inline rename, overflow menu & sheets/modals
    var searchOpen by rememberSaveable(session?.id) { mutableStateOf(false) }
    var searchQuery by rememberSaveable(session?.id) { mutableStateOf("") }
    var searchMatchCursor by rememberSaveable(session?.id) { mutableIntStateOf(0) }
    var searchJumpTrigger by remember(session?.id) { mutableIntStateOf(0) }
    var renamingActive by rememberSaveable(session?.id) { mutableStateOf(false) }
    var renameDraft by rememberSaveable(session?.id) { mutableStateOf("") }
    var overflowExpanded by remember { mutableStateOf(false) }
    var activeSheet by remember { mutableStateOf(ActiveComposerSheet.NONE) }
    var activeModal by remember { mutableStateOf(ActiveSessionModal.NONE) }

    // Composer text + selection, attachments & autocomplete dismissal.
    // Kept as MutableState (not delegated `by`) so keystrokes ONLY recompose the isolated
    // composer dock instead of recomposing ThreadWorkspaceScreen and the transcript LazyColumn.
    val composerContextKey = session?.id ?: "draft-composer"
    val composerExternalEditSeqState = remember(composerContextKey) { mutableLongStateOf(0L) }
    val savedSessionDraft = if (session != null) uiState.sessionDrafts[session.id] else null
    val draftDiscardSeq = session?.let { uiState.draftDiscardSeqBySession[it.id] ?: 0L } ?: 0L
    val composerValueState = rememberSaveable(
        composerContextKey,
        stateSaver = boundedTextFieldValueSaver(),
    ) {
        val initialPrompt = if (session != null) {
            savedSessionDraft?.text.orEmpty()
        } else {
            draft?.prompt.orEmpty()
        }
        mutableStateOf(
            TextFieldValue(
                text = initialPrompt,
                selection = TextRange(initialPrompt.length),
            ),
        )
    }
    LaunchedEffect(composerContextKey) {
        if (composerValueState.value.text.isEmpty()) {
            val ramText = if (session != null) {
                savedSessionDraft?.text.orEmpty()
            } else {
                draft?.prompt.orEmpty()
            }
            if (ramText.length > MAX_SAVEABLE_COMPOSER_CHARS) {
                composerValueState.value = TextFieldValue(
                    text = ramText,
                    selection = TextRange(ramText.length),
                )
                composerExternalEditSeqState.longValue++
            }
        }
    }
    val composerAttachments = remember(composerContextKey) {
        mutableStateListOf<ContextAttachment>().apply {
            if (session != null) {
                savedSessionDraft?.attachments?.let { addAll(it) }
            } else if (isDraftMode && draft != null) {
                addAll(draft.attachments)
            }
        }
    }
    var attachmentError by remember(composerContextKey) { mutableStateOf<String?>(null) }
    var dismissedAutocompleteText by remember(composerContextKey) { mutableStateOf<String?>(null) }
    var composerExpanded by remember(composerContextKey) { mutableStateOf(false) }
    val clipboard = rememberPlatformClipboard()
    val currentLocale = LocalSkeinLocale.current

    val draftSyncScope = rememberCoroutineScope()
    var pendingDraftSyncJob by remember(composerContextKey) { mutableStateOf<Job?>(null) }
    var hasUnsyncedDraftText by remember(composerContextKey) { mutableStateOf(false) }
    val latestActionsForDraft by rememberUpdatedState(actions)
    val scopedSessionIdForDraft = session?.id
    val scopedIsDraftModeForDraft = isDraftMode

    fun cancelPendingDraftSync() {
        pendingDraftSyncJob?.cancel()
        pendingDraftSyncJob = null
        hasUnsyncedDraftText = false
    }

    fun syncComposerDraft(
        nextText: String = composerValueState.value.text,
        nextAttachments: List<ContextAttachment> = composerAttachments.toList(),
    ) {
        cancelPendingDraftSync()
        if (scopedSessionIdForDraft != null) {
            latestActionsForDraft.onUpdateSessionDraft(scopedSessionIdForDraft, nextText, nextAttachments)
        } else if (scopedIsDraftModeForDraft) {
            latestActionsForDraft.onUpdateDraftSession { d ->
                d.copy(prompt = nextText, attachments = nextAttachments)
            }
        }
    }

    fun scheduleDebouncedDraftTextSync() {
        hasUnsyncedDraftText = true
        pendingDraftSyncJob?.cancel()
        pendingDraftSyncJob = draftSyncScope.launch {
            delay(250L)
            syncComposerDraft()
        }
    }

    DisposableEffect(composerContextKey) {
        val disposedSessionId = scopedSessionIdForDraft
        val disposedIsDraftMode = scopedIsDraftModeForDraft
        onDispose {
            val hadPending = hasUnsyncedDraftText
            pendingDraftSyncJob?.cancel()
            pendingDraftSyncJob = null
            hasUnsyncedDraftText = false
            if (hadPending) {
                val textNow = composerValueState.value.text
                val attsNow = composerAttachments.toList()
                if (disposedSessionId != null) {
                    latestActionsForDraft.onUpdateSessionDraft(disposedSessionId, textNow, attsNow)
                } else if (disposedIsDraftMode) {
                    latestActionsForDraft.onUpdateDraftSession { d ->
                        d.copy(prompt = textNow, attachments = attsNow)
                    }
                }
            }
        }
    }

    fun flushUnsyncedDraftText() {
        if (hasUnsyncedDraftText) {
            syncComposerDraft()
        }
    }

    val draftProjectIdNow = if (session == null) draft?.projectId.orEmpty() else ""
    var prevDraftProjectId by remember(composerContextKey) { mutableStateOf(draftProjectIdNow) }
    LaunchedEffect(composerContextKey, draftProjectIdNow) {
        if (session == null) {
            val isProjectSwitch = prevDraftProjectId.isNotEmpty() &&
                draftProjectIdNow.isNotEmpty() &&
                prevDraftProjectId != draftProjectIdNow
            val isInitialDraftLoad = prevDraftProjectId.isEmpty() &&
                draftProjectIdNow.isNotEmpty() &&
                composerValueState.value.text.isEmpty() &&
                composerAttachments.isEmpty() &&
                draft != null &&
                hasComposerDraftContent(draft.prompt, draft.attachments)
            if (isProjectSwitch || isInitialDraftLoad) {
                val nextPrompt = draft?.prompt.orEmpty()
                val nextAtts = draft?.attachments.orEmpty()
                cancelPendingDraftSync()
                composerValueState.value = TextFieldValue(
                    text = nextPrompt,
                    selection = TextRange(nextPrompt.length),
                )
                composerAttachments.clear()
                composerAttachments.addAll(nextAtts)
                attachmentError = null
                dismissedAutocompleteText = null
                composerExternalEditSeqState.longValue++
            }
        }
        if (draftProjectIdNow.isNotEmpty()) {
            prevDraftProjectId = draftProjectIdNow
        }
    }

    var lastHandledDiscardSeq by remember(composerContextKey) { mutableLongStateOf(draftDiscardSeq) }
    LaunchedEffect(composerContextKey, draftDiscardSeq) {
        if (session != null && draftDiscardSeq > lastHandledDiscardSeq) {
            lastHandledDiscardSeq = draftDiscardSeq
            cancelPendingDraftSync()
            if (composerValueState.value.text.isNotEmpty() || composerAttachments.isNotEmpty()) {
                composerValueState.value = TextFieldValue("")
                composerAttachments.clear()
                attachmentError = null
                composerExternalEditSeqState.longValue++
            }
        }
    }

    var wasSubmittingDraft by remember(composerContextKey) { mutableStateOf(false) }
    LaunchedEffect(composerContextKey, isDraftMode, draft?.isSubmitting, draft?.prompt, draft?.attachments) {
        val currentlySubmitting = isDraftMode && draft?.isSubmitting == true
        if (wasSubmittingDraft && !currentlySubmitting && draft != null) {
            if (composerValueState.value.text.isEmpty() && composerAttachments.isEmpty() &&
                hasComposerDraftContent(draft.prompt, draft.attachments)
            ) {
                composerValueState.value = TextFieldValue(
                    text = draft.prompt,
                    selection = TextRange(draft.prompt.length),
                )
                composerAttachments.clear()
                composerAttachments.addAll(draft.attachments)
                composerExternalEditSeqState.longValue++
            }
        }
        wasSubmittingDraft = currentlySubmitting
    }

    fun appendPickedAttachments(pickedList: List<ContextAttachment>) {
        if (pickedList.isEmpty()) return
        val mergeResult = mergeComposerUploadedAttachmentsWithOrdinals(
            existing = composerAttachments.toList(),
            incoming = pickedList,
        )
        composerAttachments.clear()
        composerAttachments.addAll(mergeResult.merged)
        attachmentError = null
        if (mergeResult.insertedImageOrdinals.isNotEmpty()) {
            val updated = insertImageMentionsAtSelection(
                value = composerValueState.value,
                ordinals = mergeResult.insertedImageOrdinals,
            )
            composerValueState.value = updated
            composerExternalEditSeqState.longValue++
            dismissedAutocompleteText = null
            syncComposerDraft(
                nextText = updated.text,
                nextAttachments = composerAttachments.toList(),
            )
        } else {
            syncComposerDraft(nextAttachments = composerAttachments.toList())
        }
    }

    val attachmentPicker = rememberPlatformAttachmentPicker(
        onPicked = { picked -> appendPickedAttachments(picked) },
        onError = { message ->
            attachmentError = message
        },
    )

    // Defer non-critical metadata refreshes until after the 260ms push transition completes
    // so snapshot decode storms never stutter the screen-push animation.
    val latestUiState by rememberUpdatedState(uiState)
    val isHostInteractiveForRoles = resolvedHostState != null &&
        (uiState.demoMode || resolvedHostState.isLive || resolvedHostState.host.connected)
    var attemptedRolesRefreshHostId by remember(resolvedHostId) { mutableStateOf<String?>(null) }
    fun ensureHostRolesLoaded(forceAttempt: Boolean = false) {
        if (resolvedHostId.isBlank()) return
        val stateNow = latestUiState
        val hostNow = stateNow.resolveHostState(resolvedHostId) ?: return
        val interactiveNow = stateNow.demoMode || hostNow.isLive || hostNow.host.connected
        if (!interactiveNow || hostNow.roles.isNotEmpty()) return
        if (!forceAttempt && attemptedRolesRefreshHostId == resolvedHostId) return
        attemptedRolesRefreshHostId = resolvedHostId
        actions.onRefreshModelRoles(resolvedHostId, false)
    }

    LaunchedEffect(
        session?.id,
        currentWorktreeId,
        resolvedHostId,
        resolvedProjectId,
        isHostInteractiveForRoles,
    ) {
        if (!reducedMotion) {
            delay(280L)
        }
        val stateNow = latestUiState
        ensureHostRolesLoaded(forceAttempt = false)
        if (session != null && stateNow.sessionCommands[session.id] == null) {
            actions.onRefreshSessionCommands(session.id)
        }
        if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
            if (stateNow.worktrees[resolvedProjectId] == null) {
                actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
            }
            if (isGitProject && stateNow.branches[resolvedProjectId] == null) {
                actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
            }
            if (!isGitProject) {
                actions.onLoadWorkspaceArtifacts(resolvedHostId, resolvedProjectId, currentWorktreeId, "", "")
            }
            actions.onRefreshPeers(resolvedHostId, resolvedProjectId)
        }
        if (resolvedHostId.isNotBlank() && currentWorktreeId.isNotBlank() &&
            stateNow.worktreeFiles[currentWorktreeId] == null
        ) {
            actions.onRefreshWorktreeFiles(resolvedHostId, currentWorktreeId, "")
        }
    }

    // Auto-surface CommitMergeSheet if linear merge conflicts appear (Git workspaces only)
    LaunchedEffect(uiState.commitConflictFiles, isGitProject) {
        if (isGitProject && uiState.commitConflictFiles.isNotEmpty() && session != null && activeModal == ActiveSessionModal.NONE) {
            activeModal = ActiveSessionModal.COMMIT_MERGE
        }
    }

    val workspaceImageCacheScopeKey = remember(resolvedHostId, resolvedProjectId, currentWorktreeId) {
        "$resolvedHostId|$resolvedProjectId|$currentWorktreeId"
    }
    val loadWorkspaceImage: (suspend (String) -> ByteArray?)? = remember(
        resolvedHostId,
        resolvedProjectId,
        currentWorktreeId,
        actions,
    ) {
        if (resolvedHostId.isBlank()) {
            null
        } else {
            { imgPath ->
                actions.onReadWorkspaceFileBytes(
                    resolvedHostId,
                    resolvedProjectId,
                    currentWorktreeId,
                    imgPath,
                )
            }
        }
    }
    val isRunning = isSessionEffectivelyRunning(session, timeline)
    val isTurnActive = isRunning || session?.status == ProtocolConstants.SESSION_WAITING_APPROVAL
    val currentSessionIdTrimmed = session?.id?.trim().orEmpty()
    val directChildSessions = remember(currentSessionIdTrimmed, uiState.sessions) {
        if (currentSessionIdTrimmed.isEmpty()) {
            emptyList()
        } else {
            uiState.sessions.filter { sess ->
                sess.parentSessionId.trim() == currentSessionIdTrimmed && sess.id.trim() != currentSessionIdTrimmed
            }
        }
    }
    val relevantSubagentTimelines = if (directChildSessions.isEmpty()) {
        emptyList()
    } else {
        directChildSessions.map { child -> child.id to uiState.timelines[child.id] }
    }
    val activeSubagents = remember(
        currentSessionIdTrimmed,
        directChildSessions,
        relevantSubagentTimelines,
        uiState.approvals,
        uiState.peerPresences,
    ) {
        if (currentSessionIdTrimmed.isEmpty() || directChildSessions.isEmpty()) {
            emptyList()
        } else {
            val scopedSessions = buildList(directChildSessions.size + 1) {
                session?.let { add(it) }
                addAll(directChildSessions)
            }
            val scopedTimelines = HashMap<String, SessionTimeline>(relevantSubagentTimelines.size)
            for ((cid, tl) in relevantSubagentTimelines) {
                if (tl != null) scopedTimelines[cid] = tl
            }
            resolveActiveSubagentsForParent(
                parentId = currentSessionIdTrimmed,
                sessions = scopedSessions,
                timelines = scopedTimelines,
                approvals = uiState.approvals,
                peerPresences = uiState.peerPresences,
            )
        }
    }
    val peerFallbackLabel = skeinString(SkeinStr.peer_sender_fallback)
    val activeSessionId = session?.id.orEmpty()
    val activeParentSessionId = session?.parentSessionId.orEmpty()
    val activeSessionHarness = session?.harness.orEmpty()
    val diffSummaryForTimeline = remember(isGitProject, sessionDiff?.files, sessionDiff?.totalAdditions, sessionDiff?.totalDeletions) {
        if (isGitProject) computeTimelineDiffSummary(sessionDiff) else null
    }
    val timelineContentFingerprint = rememberTimelineContentFingerprint(timeline)
    val workspaceArtifacts = uiState.artifactsForWorkspace(resolvedHostId, resolvedProjectId, currentWorktreeId)
    val workspaceArtifactPaths = remember(workspaceArtifacts) {
        workspaceArtifacts?.artifacts?.map { it.path }.orEmpty()
    }
    val diffFilesForArtifacts = if (isGitProject) sessionDiff?.files.orEmpty() else emptyList()
    val latestTimelineForArtifacts by rememberUpdatedState(timeline)
    var lastArtifactPathsSessionId by remember { mutableStateOf(activeSessionId) }
    val recentArtifactPaths by produceState(
        emptyList(),
        activeSessionId,
        timelineContentFingerprint,
        diffFilesForArtifacts,
        effectiveWorktreeFiles,
        workspaceArtifactPaths,
    ) {
        if (lastArtifactPathsSessionId != activeSessionId) {
            lastArtifactPathsSessionId = activeSessionId
            value = emptyList()
        }
        val snapshotTimeline = latestTimelineForArtifacts
        if (snapshotTimeline == null &&
            diffFilesForArtifacts.isEmpty() &&
            workspaceArtifactPaths.isEmpty()
        ) {
            value = emptyList()
            return@produceState
        }
        value = withContext(Dispatchers.Default) {
            collectRecentPreviewArtifactPaths(
                timeline = snapshotTimeline,
                diffFiles = diffFilesForArtifacts,
                worktreeFiles = effectiveWorktreeFiles,
                workspaceArtifactPaths = workspaceArtifactPaths,
            )
        }
    }
    val hasPeerMessagesInTimeline = remember(timelineContentFingerprint) {
        if (timeline == null) {
            false
        } else {
            timeline.peerMessages.isNotEmpty() ||
                timeline.messages.any {
                    it.role == ProtocolConstants.ROLE_USER &&
                        isLikelyPeerTurnPrompt(it.content)
                }
        }
    }
    val scopedPeerSessions = remember(
        session != null,
        hasPeerMessagesInTimeline,
        uiState.sessions,
        activeSessionId,
        activeParentSessionId,
        resolvedProjectId,
    ) {
        if (session == null) {
            emptyList()
        } else if (hasPeerMessagesInTimeline) {
            uiState.sessions.filter { candidate ->
                candidate.id == activeSessionId ||
                    candidate.parentSessionId == activeSessionId ||
                    (activeParentSessionId.isNotBlank() && candidate.id == activeParentSessionId) ||
                    (resolvedProjectId.isNotBlank() && candidate.projectId == resolvedProjectId)
            }
        } else {
            uiState.sessions.filter { candidate ->
                candidate.id == activeSessionId ||
                    candidate.parentSessionId == activeSessionId ||
                    (activeParentSessionId.isNotBlank() && candidate.id == activeParentSessionId)
            }
        }
    }
    val scopedPeerSessionSummaries = remember(scopedPeerSessions, isGitProject) {
        scopedPeerSessions.map { candidate ->
            ScopedPeerSessionSummary(
                id = candidate.id,
                parentSessionId = candidate.parentSessionId,
                title = candidate.title,
                harness = candidate.harness,
                branch = if (isGitProject) candidate.sourceContext?.branch.orEmpty() else "",
            )
        }
    }
    val scopedPeerIdSet = remember(
        session != null,
        hasPeerMessagesInTimeline,
        activeSessionId,
        activeParentSessionId,
        scopedPeerSessions,
        timelineContentFingerprint,
    ) {
        if (session == null || !hasPeerMessagesInTimeline) {
            emptySet()
        } else {
            buildSet {
                add(activeSessionId)
                if (activeParentSessionId.isNotBlank()) add(activeParentSessionId)
                scopedPeerSessions.forEach { add(it.id) }
                timeline?.peerMessages?.forEach { pm ->
                    if (pm.fromSessionId.isNotBlank()) add(pm.fromSessionId)
                    if (pm.toSessionId.isNotBlank()) add(pm.toSessionId)
                }
            }
        }
    }
    val scopedPeerPresences = remember(scopedPeerIdSet, uiState.peerPresences) {
        if (scopedPeerIdSet.isEmpty()) {
            emptyMap()
        } else {
            uiState.peerPresences.filterKeys { it in scopedPeerIdSet }
        }
    }
    val scopedPeerPresenceSummaries = remember(scopedPeerPresences, isGitProject) {
        scopedPeerPresences.entries
            .sortedBy { it.key }
            .map { (sidKey, presence) ->
                ScopedPeerPresenceSummary(
                    sessionId = sidKey,
                    title = presence.title,
                    harness = presence.harness,
                    branch = if (isGitProject) presence.branch else "",
                )
            }
    }
    val timelineItems = remember(
        timelineContentFingerprint,
        activeSessionId,
        activeParentSessionId,
        activeSessionHarness,
        isGitProject,
        diffSummaryForTimeline,
        isRunning,
        scopedPeerSessionSummaries,
        scopedPeerPresenceSummaries,
        peerFallbackLabel,
    ) {
        if (timeline == null || activeSessionId.isBlank()) emptyList()
        else resolveCachedInterleavedTimelineItems(
            timeline = timeline,
            sessionId = activeSessionId,
            sessionHarness = activeSessionHarness,
            diff = if (isGitProject) sessionDiff else null,
            diffSummary = if (isGitProject) diffSummaryForTimeline else null,
            isSessionRunning = isRunning,
            scopedPeerSessions = scopedPeerSessions,
            scopedPeerPresences = scopedPeerPresences,
            peerSessionSummaries = scopedPeerSessionSummaries,
            peerPresenceSummaries = scopedPeerPresenceSummaries,
            peerFallbackLabel = peerFallbackLabel,
            precomputedContentFingerprint = timelineContentFingerprint,
            isGitProject = isGitProject,
        )
    }

    // In-thread search matches: surface SessionErrorItem when search query matches lastError
    val renderableTimelineItems = remember(timelineItems, searchQuery, isGitProject) {
        val q = searchQuery.trim()
        timelineItems.filter { item ->
            item !is TimelineDisplayItem.SessionErrorItem ||
                (q.isNotEmpty() && timelineItemMatchesQuery(item, q, isGitProject = isGitProject))
        }
    }
    val bgWaitingIds = remember(session, isTurnActive, timelineItems) {
        if (session == null || isTurnActive || !session.hasBackgroundActivity()) {
            emptySet()
        } else {
            val subagentItems = timelineItems.flatMap { entry ->
                (entry as? TimelineDisplayItem.AssistantTurnBlock)
                    ?.activitySummary
                    ?.subagentItems()
                    .orEmpty()
            }
            resolveBackgroundWaitingDispatchedIds(session = session, items = subagentItems)
        }
    }
    val activeBgTools = remember(session, isTurnActive) {
        if (session == null || isTurnActive) {
            emptyMap()
        } else {
            resolveActiveBackgroundToolMap(session)
        }
    }
    val searchMatchedIndices = remember(renderableTimelineItems, searchQuery, isGitProject) {
        val q = searchQuery.trim()
        if (q.isEmpty()) emptyList()
        else renderableTimelineItems.mapIndexedNotNull { idx, item ->
            if (timelineItemMatchesQuery(item, q, isGitProject = isGitProject)) idx else null
        }
    }
    val activeSessionKey = session?.id.orEmpty()
    val activeToolFallback = remember(activeSessionId, uiState.digests, uiState.peerPresences) {
        if (activeSessionId.isBlank()) {
            ""
        } else {
            uiState.digests[activeSessionId]?.activeTool?.trim()?.takeIf { it.isNotEmpty() }
                ?: uiState.peerPresences[activeSessionId]?.activeTool?.trim().orEmpty()
        }
    }
    val bottomLiveStatus = remember(
        session,
        timelineContentFingerprint,
        renderableTimelineItems,
        pendingApproval,
        activeToolFallback,
        isDraftMode,
        draft?.isSubmitting,
    ) {
        TimelineLiveStatusFallback.resolveFromTimeline(
            session = session,
            timeline = timeline,
            items = renderableTimelineItems,
            pendingApproval = pendingApproval,
            activeToolFallback = activeToolFallback,
            isStartingSession = isDraftMode && draft?.isSubmitting == true,
        )
    }
    val hasWorkspaceImageLoader = loadWorkspaceImage != null
    var segmentWarmGeneration by remember(activeSessionKey) { mutableIntStateOf(0) }
    var streamingSegments by remember(activeSessionKey) {
        mutableStateOf<Map<StreamingMarkdownSegmentKey, MarkdownSegmentedDocument>>(emptyMap())
    }
    val coldSegmentKeysSignature = remember(renderableTimelineItems, hasWorkspaceImageLoader, streamingSegments) {
        timelineMarkdownWarmSignature(renderableTimelineItems, hasWorkspaceImageLoader, streamingSegments)
    }
    val virtualizedTimeline = remember(
        renderableTimelineItems,
        hasWorkspaceImageLoader,
        segmentWarmGeneration,
        streamingSegments,
    ) {
        buildVirtualizedTimelineProjection(
            items = renderableTimelineItems,
            hasImageLoader = hasWorkspaceImageLoader,
            streamingSegments = streamingSegments,
        )
    }
    LaunchedEffect(coldSegmentKeysSignature, hasWorkspaceImageLoader) {
        if (coldSegmentKeysSignature.isEmpty()) return@LaunchedEffect
        val snapshot = renderableTimelineItems
        val wanted = coldSegmentKeysSignature.toSet()
        val produced = withContext(Dispatchers.Default) {
            val streamingOut = LinkedHashMap<StreamingMarkdownSegmentKey, MarkdownSegmentedDocument>()
            for (item in snapshot) {
                if (!coroutineContext.isActive) break
                val block = item as? TimelineDisplayItem.AssistantTurnBlock ?: continue
                val content = block.message?.content.orEmpty()
                if (content.length <= LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS) continue
                val hash = fastStringHash(content)
                if (Triple(block.key, content.length, hash) !in wanted) continue
                val cacheKey = markdownSegmentCacheKeyOf(content, false, hasWorkspaceImageLoader)
                if (!block.isStreaming && markdownSegmentCache.get(cacheKey) != null) continue
                val doc = segmentMarkdownForTimeline(
                    markdown = content,
                    isStreaming = block.isStreaming,
                    showInlineGallery = true,
                    hasImageLoader = hasWorkspaceImageLoader,
                )
                if (!coroutineContext.isActive) break
                if (shouldCacheTimelineMarkdownSegment(block.isStreaming)) {
                    markdownSegmentCache.put(cacheKey, doc)
                } else {
                    streamingOut[StreamingMarkdownSegmentKey(block.key, content.length, hash, hasWorkspaceImageLoader)] = doc
                }
            }
            streamingOut
        }
        if (produced.isNotEmpty()) {
            streamingSegments = streamingSegments + produced
        }
        segmentWarmGeneration++
    }
    val lazyTimelineRows = virtualizedTimeline.rows
    val showOlderHistoryHeader = lazyTimelineRows.isNotEmpty() && timeline?.timelineIncomplete == true
    val timelineHeaderItemCount = if (showOlderHistoryHeader) 1 else 0
    val initialTailIndex = if (lazyTimelineRows.isNotEmpty()) {
        lazyTimelineRows.size + timelineHeaderItemCount
    } else {
        0
    }
    val listState = key(activeSessionKey) {
        rememberLazyListState(initialFirstVisibleItemIndex = initialTailIndex)
    }
    val coroutineScope = rememberCoroutineScope()
    val density = LocalDensity.current
    var composerDockHeight by remember(activeSessionKey) { mutableStateOf(132.dp) }

    val autoScrollController = rememberTimelineAutoScrollController(
        sessionKey = activeSessionKey,
        listState = listState,
        items = renderableTimelineItems,
        queuedCount = timeline?.queuedTurns?.size ?: 0,
        isRunning = isRunning,
        composerDockHeight = composerDockHeight,
        isChatPaneActive = session != null && effectivePane == ThreadPane.CHAT,
        isSearchActive = searchQuery.isNotBlank(),
        reducedMotion = reducedMotion,
        liveStatusPhase = bottomLiveStatus.phase.wireValue,
        liveStatusDetailKey = if (bottomLiveStatus.active) {
            "${bottomLiveStatus.detail}#${bottomLiveStatus.activeCount}"
        } else {
            ""
        },
        headerItemCount = timelineHeaderItemCount,
        lazyRowCount = lazyTimelineRows.size,
    )

    val latestVirtualizedTimeline by rememberUpdatedState(virtualizedTimeline)
    val latestTimelineHeaderItemCount by rememberUpdatedState(timelineHeaderItemCount)
    val jumpToMarkdownAnchor: (String, Int) -> Unit = remember(
        activeSessionKey,
        listState,
        autoScrollController,
        coroutineScope,
    ) {
        { rawSlug, preferredLogicalItemIdx ->
            val targetLazyRowIdx = resolveLazyRowIndexForAnchorLink(
                rows = latestVirtualizedTimeline.rows,
                rawSlug = rawSlug,
                preferredLogicalItemIdx = preferredLogicalItemIdx,
            )
            if (targetLazyRowIdx >= 0) {
                if (activePane != ThreadPane.CHAT) {
                    activePane = ThreadPane.CHAT
                }
                autoScrollController.disengageAutoFollow()
                coroutineScope.launch {
                    listState.animateScrollToItem(latestTimelineHeaderItemCount + targetLazyRowIdx)
                }
            }
        }
    }
    SideEffect {
        anchorJumpCallbackRef.value = jumpToMarkdownAnchor
    }

    val chatCanvasBg = if (colors.isDark) colors.background else colors.surface
    val isHeaderScrolled by remember(listState, activePane) {
        derivedStateOf {
            activePane == ThreadPane.CHAT &&
                (listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 4)
        }
    }
    val headerBgColor by animateColorAsState(
        targetValue = if (isHeaderScrolled) {
            colors.headerBg
        } else {
            chatCanvasBg
        },
        animationSpec = SkeinMotion.defaultEffectsSpec(reducedMotion),
        label = "thread-header-bg",
    )
    val hasAttachedHeaderSubBar = session != null && (showReviewTabs || searchOpen)

    LaunchedEffect(searchMatchedIndices, searchMatchCursor, searchJumpTrigger, timelineHeaderItemCount) {
        if (searchMatchedIndices.isNotEmpty()) {
            val safeIdx = searchMatchCursor.coerceIn(0, searchMatchedIndices.lastIndex)
            if (safeIdx != searchMatchCursor) searchMatchCursor = safeIdx
            val targetRowIdx = latestVirtualizedTimeline.firstRowIndexForLogicalItem(searchMatchedIndices[safeIdx])
            if (targetRowIdx >= 0) {
                autoScrollController.disengageAutoFollow()
                listState.animateScrollToItem(targetRowIdx + timelineHeaderItemCount)
            }
        }
    }

    val totalAdditions = if (!isGitProject) {
        0
    } else {
        sessionDiff?.let { d ->
            d.files.sumOf { it.additions.coerceAtLeast(0) }.takeIf { it > 0 } ?: d.totalAdditions.coerceAtLeast(0)
        } ?: session?.additions ?: 0
    }
    val totalDeletions = if (!isGitProject) {
        0
    } else {
        sessionDiff?.let { d ->
            d.files.sumOf { it.deletions.coerceAtLeast(0) }.takeIf { it > 0 } ?: d.totalDeletions.coerceAtLeast(0)
        } ?: session?.deletions ?: 0
    }
    val diffFilesCount = if (isGitProject) sessionDiff?.files?.size ?: 0 else 0
    val showCommitButton = session != null && isGitProject && (
        totalAdditions > 0 ||
            totalDeletions > 0 ||
            diffFilesCount > 0 ||
            uiState.commitConflictFiles.isNotEmpty() ||
            (liveBranch.isNotBlank() && liveBranch != targetMergeBranch)
        )

    val lockWorkspaceForConnecting = uiState.isAppConnectionLocked && showBackButton
    val parentLineage = remember(session?.parentSessionId, uiState.sessions) {
        resolveParentLineage(session = session, sessions = uiState.sessions)
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(chatCanvasBg),
    ) {
        // Scroll-reactive header (Back button remains active while connecting so user can return to tabs)
        ThreadDualLayerHeader(
            session = session,
            parentLineage = parentLineage,
            projectName = projectName,
            hostName = hostName,
            hostPhase = resolvedHostState?.phase.orEmpty(),
            backgroundActive = !isTurnActive &&
                session != null &&
                !session.archived &&
                session.status != ProtocolConstants.SESSION_STOPPED &&
                session.status != ProtocolConstants.SESSION_ERROR &&
                session.hasBackgroundActivity(),
            liveBranch = liveBranch,
            sourceSnapshotBranch = sourceSnapshotBranch,
            overlapCount = sessionOverlaps.size,
            totalAdditions = totalAdditions,
            totalDeletions = totalDeletions,
            hasCommitConflicts = isGitProject && uiState.commitConflictFiles.isNotEmpty(),
            headerColor = headerBgColor,
            showBottomHairline = isHeaderScrolled && !hasAttachedHeaderSubBar,
            searchOpen = searchOpen,
            showBackButton = showBackButton,
            showCommitButton = showCommitButton,
            isGitProject = isGitProject,
            wideReadingMode = uiState.wideReadingMode,
            renamingActive = renamingActive,
            renameDraft = renameDraft,
            overflowExpanded = overflowExpanded,
            disableHeaderContent = lockWorkspaceForConnecting,
            onBack = {
                focusManager.clearFocus(force = true)
                onBack()
            },
            onOpenParentThread = { parentId ->
                focusManager.clearFocus(force = true)
                actions.onOpenThread(parentId)
            },
            onStartRename = {
                if (session != null) {
                    renameDraft = session.title
                    renamingActive = true
                }
            },
            onRenameDraftChange = { renameDraft = it },
            onCommitRename = {
                val trimmed = renameDraft.trim()
                if (session != null && trimmed.isNotEmpty()) {
                    actions.onRenameSession(session.id, trimmed)
                }
                renamingActive = false
            },
            onCancelRename = { renamingActive = false },
            onOpenCommitSheet = {
                if (isGitProject) {
                    focusManager.clearFocus()
                    activeModal = ActiveSessionModal.COMMIT_MERGE
                }
            },
            onToggleSearch = {
                searchOpen = !searchOpen
                if (!searchOpen) {
                    searchQuery = ""
                    searchMatchCursor = 0
                }
            },
            onToggleOverflow = { overflowExpanded = it },
            onOpenHandoff = {
                overflowExpanded = false
                focusManager.clearFocus()
                actions.onClearHandoffPreview()
                activeModal = ActiveSessionModal.HANDOFF
            },
            onOpenPeers = {
                overflowExpanded = false
                focusManager.clearFocus()
                activeModal = ActiveSessionModal.PEERS
            },
            onOpenMemories = {
                overflowExpanded = false
                focusManager.clearFocus()
                activeModal = ActiveSessionModal.MEMORIES
            },
            onOpenPty = {
                overflowExpanded = false
                if (session != null) {
                    actions.onOpenPty(
                        session.hostId,
                        session.worktreeId,
                        activeWorktree?.path.orEmpty(),
                        80,
                        24,
                    )
                }
            },
            onTogglePin = {
                overflowExpanded = false
                if (session != null && !session.archived) {
                    actions.onSetSessionPinned(session.id, !session.pinned)
                }
            },
            onToggleArchive = {
                overflowExpanded = false
                if (session != null) {
                    actions.onArchiveSession(session.id, !session.archived)
                }
            },
            onToggleWideReading = {
                overflowExpanded = false
                actions.onToggleWideReading()
            },
        )

        Column(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .skeinDisabledGrayscale(disabled = lockWorkspaceForConnecting),
        ) {
        // Inline Timeline Search Bar
        AnimatedVisibility(
            visible = searchOpen && session != null,
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            ThreadSearchStrip(
                query = searchQuery,
                matchCount = searchMatchedIndices.size,
                activeMatchIndex = searchMatchCursor,
                containerColor = headerBgColor,
                onQueryChanged = {
                    searchQuery = it
                    searchMatchCursor = 0
                    if (activePane != ThreadPane.CHAT) activePane = ThreadPane.CHAT
                },
                onPrevMatch = {
                    if (searchMatchedIndices.isNotEmpty()) {
                        searchMatchCursor = (searchMatchCursor - 1 + searchMatchedIndices.size) % searchMatchedIndices.size
                        searchJumpTrigger++
                    }
                },
                onNextMatch = {
                    if (searchMatchedIndices.isNotEmpty()) {
                        searchMatchCursor = (searchMatchCursor + 1) % searchMatchedIndices.size
                        searchJumpTrigger++
                    }
                },
                onClose = {
                    searchOpen = false
                    searchQuery = ""
                    searchMatchCursor = 0
                },
            )
        }

        // Physics-animated sliding workspace bar (adaptive for Git vs Folder)
        if (showReviewTabs && session != null) {
            val diffBadge = if (totalAdditions > 0 || totalDeletions > 0) {
                diffFilesCount.coerceAtLeast(1)
            } else {
                0
            }
            val artifactsCount = uiState.artifactsForWorkspace(resolvedHostId, resolvedProjectId, currentWorktreeId)
                ?.artifacts?.size ?: 0
            val paneLabels = visiblePanes.map { pane ->
                when (pane) {
                    ThreadPane.CHAT -> skeinString(SkeinStr.thread_tab_chat)
                    ThreadPane.ARTIFACTS -> skeinString(SkeinStr.thread_tab_artifacts)
                    ThreadPane.DIFF -> skeinString(SkeinStr.thread_tab_diff)
                    ThreadPane.FILES -> skeinString(SkeinStr.thread_tab_files)
                    ThreadPane.PLAN -> skeinString(SkeinStr.thread_tab_plan)
                }
            }
            val paneBadges = visiblePanes.map { pane ->
                when (pane) {
                    ThreadPane.CHAT -> 0
                    ThreadPane.ARTIFACTS -> artifactsCount
                    ThreadPane.DIFF -> if (isGitProject) diffBadge else 0
                    ThreadPane.FILES -> if (isGitProject) diffFilesCount else 0
                    ThreadPane.PLAN -> planSteps.size
                }
            }
            Surface(
                color = headerBgColor,
                modifier = Modifier.fillMaxWidth(),
            ) {
                SkeinSlidingPillBar(
                    labels = paneLabels,
                    selectedIndex = visiblePanes.indexOf(effectivePane).coerceAtLeast(0),
                    onSelect = { idx ->
                        activePane = visiblePanes.getOrElse(idx) { ThreadPane.CHAT }
                    },
                    height = 28.dp,
                    badgeCounts = paneBadges,
                    modifier = Modifier.padding(horizontal = 12.dp, vertical = 3.dp),
                )
            }
        }
        if (isHeaderScrolled && hasAttachedHeaderSubBar) {
            HorizontalDivider(
                thickness = 0.5.dp,
                color = SkeinTheme.tokens.hairlineBorder,
            )
        }

        // Archived session notice banner with one-tap Reactivate action
        AnimatedVisibility(
            visible = session?.archived == true,
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            if (session != null) {
                val tokens = SkeinTheme.tokens
                Surface(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    shape = RoundedCornerShape(10.dp),
                    color = lerp(SkeinTheme.cardBg, tokens.statusDone, 0.10f),
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        Icon(
                            imageVector = Icons.Outlined.Archive,
                            contentDescription = null,
                            tint = colors.textMuted,
                            modifier = Modifier.size(16.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.archived_sessions_banner_body),
                            color = colors.text,
                            style = MaterialTheme.typography.bodySmall,
                            modifier = Modifier.weight(1f),
                        )
                        SkeinCompactSurface(
                            onClick = { actions.onArchiveSession(session.id, false) },
                            shape = RoundedCornerShape(8.dp),
                            color = tokens.statusDone,
                            contentColor = SkeinTokens.contrastInk(tokens.statusDone),
                        ) {
                            Row(
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 30.dp)
                                    .padding(horizontal = 10.dp, vertical = 5.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Unarchive,
                                    contentDescription = null,
                                    modifier = Modifier.size(14.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.thread_action_reactivate),
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                            }
                        }
                    }
                }
            }
        }

        // Quiet, dismissible cross-session approval Peek chip when another session needs approval
        val otherSessionApprovals = uiState.otherSessionPendingApprovals
        val otherApprovalKey = remember(otherSessionApprovals) {
            otherSessionApprovals.joinToString(",") { it.approvalId }
        }
        var peekChipDismissed by remember(session?.id, otherApprovalKey) { mutableStateOf(false) }
        if (session != null && otherSessionApprovals.isNotEmpty() && !peekChipDismissed) {
            CrossSessionApprovalPeekChip(
                count = otherSessionApprovals.size,
                onOpenPeek = actions.onOpenApprovalPeek,
                onDismiss = { peekChipDismissed = true },
            )
        }

        // Main Workspace Content (Directional Tab AnimatedContent — strictly NO outer HorizontalPager!)
        if (session != null) {
            val sid = session.id
            AnimatedContent(
                targetState = effectivePane,
                transitionSpec = {
                    val fromIdx = visiblePanes.indexOf(initialState).coerceAtLeast(0)
                    val toIdx = visiblePanes.indexOf(targetState).coerceAtLeast(0)
                    SkeinMotion.tabSwitchTransition(
                        direction = toIdx - fromIdx,
                        reducedMotion = reducedMotion,
                    )
                },
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                label = "thread_pane_switch",
            ) { pane ->
                when (pane) {
                    ThreadPane.CHAT -> {
                        val expandedThoughts = threadUiState.expandedThoughts
                        val expandedTools = threadUiState.expandedTools
                        val expandedActivityItems = threadUiState.expandedActivityItems
                        val expandedPeerKeys = threadUiState.expandedPeerKeys
                        val expandedTurnMetrics = threadUiState.expandedTurnMetrics
                        val peerTimelineMessages = remember(renderableTimelineItems) {
                            renderableTimelineItems
                                .filterIsInstance<TimelineDisplayItem.PeerMessageItem>()
                                .map { it.peerMessage }
                        }
                        val peerRepliesByParent = remember(
                            sid,
                            peerTimelineMessages,
                            uiState.peerPresences,
                            uiState.sessions,
                            isGitProject,
                        ) {
                            indexPeerRepliesByParentId(
                                currentSessionId = sid,
                                allPeerMessages = peerTimelineMessages,
                                presences = uiState.peerPresences,
                                sessions = uiState.sessions,
                                isGitProject = isGitProject,
                            )
                        }
                        val jumpToPeerMessage: (String) -> Unit = remember(
                            renderableTimelineItems,
                            timelineHeaderItemCount,
                            expandedPeerKeys,
                            listState,
                            autoScrollController,
                        ) {
                            { targetId ->
                                val tid = targetId.trim()
                                val targetIdx = renderableTimelineItems.indexOfFirst {
                                    it is TimelineDisplayItem.PeerMessageItem &&
                                        it.peerMessage.id.trim() == tid
                                }
                                if (targetIdx >= 0) {
                                    val targetRowIdx = latestVirtualizedTimeline.firstRowIndexForLogicalItem(targetIdx)
                                    if (targetRowIdx >= 0) {
                                        autoScrollController.disengageAutoFollow()
                                        expandedPeerKeys[renderableTimelineItems[targetIdx].key] = true
                                        coroutineScope.launch {
                                            listState.animateScrollToItem(targetRowIdx + timelineHeaderItemCount)
                                        }
                                    }
                                }
                            }
                        }

                        val showJumpToBottom by remember(listState, lazyTimelineRows.size, searchQuery) {
                            derivedStateOf {
                                lazyTimelineRows.isNotEmpty() &&
                                    listState.canScrollForward &&
                                    (!autoScrollController.autoFollow || searchQuery.isNotBlank())
                            }
                        }

                        val onInspectUserAttachment: (ContextAttachment) -> Unit = remember(
                            markdownLinkContext,
                            resolvedHostId,
                        ) {
                            { att ->
                                val parsed = buildFileLinkFromAttachment(
                                    path = att.path,
                                    startLine = att.startLine,
                                    endLine = att.endLine,
                                    context = markdownLinkContext,
                                )
                                if (resolvedHostId.isNotBlank() &&
                                    parsed.matchedDiffFile == null &&
                                    isPreviewableArtifactExtension(parsed.fileName)
                                ) {
                                    previewArtifactPath = parsed.attachPath
                                } else {
                                    inspectedFileLink = parsed
                                }
                            }
                        }
                        val onInspectUserAnnotation: (InlineAnnotation) -> Unit = remember(markdownLinkContext) {
                            { ann ->
                                inspectedFileLink = buildFileLinkFromAttachment(
                                    path = ann.filePath,
                                    startLine = ann.line,
                                    endLine = ann.line,
                                    context = markdownLinkContext,
                                )
                            }
                        }

                        Box(modifier = Modifier.fillMaxSize()) {
                            val timelineHorizontalPad = if (uiState.wideReadingMode) 10.dp else 16.dp
                            val itemMeasureModifier = if (uiState.wideReadingMode) {
                                Modifier.fillMaxWidth()
                            } else {
                                Modifier
                                    .fillMaxWidth()
                                    .widthIn(max = SkeinTokens.ProseMaxWidth)
                            }
                            val collapseOnBgTapModifier = if (composerExpanded) {
                                Modifier.pointerInput(composerExpanded) {
                                    awaitEachGesture {
                                        awaitFirstDown(
                                            requireUnconsumed = false,
                                            pass = PointerEventPass.Final,
                                        )
                                        val up = waitForUpOrCancellation(pass = PointerEventPass.Final)
                                        if (up != null && !up.isConsumed) {
                                            focusManager.clearFocus()
                                            if (composerValueState.value.text.isBlank() &&
                                                composerAttachments.isEmpty() &&
                                                activeSheet == ActiveComposerSheet.NONE
                                            ) {
                                                composerExpanded = false
                                            }
                                        }
                                    }
                                }
                            } else {
                                Modifier
                            }
                            val hasEmptyStateItem = lazyTimelineRows.isEmpty() && timeline?.queuedTurns.orEmpty().isEmpty()
                            LazyColumn(
                                state = listState,
                                modifier = Modifier
                                    .fillMaxSize()
                                    .nestedScroll(autoScrollController.nestedScrollConnection)
                                    .then(collapseOnBgTapModifier),
                                contentPadding = PaddingValues(
                                    start = timelineHorizontalPad,
                                    end = timelineHorizontalPad,
                                    top = 12.dp,
                                    bottom = composerDockHeight + 24.dp,
                                ),
                                verticalArrangement = Arrangement.spacedBy(0.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                            ) {
                                if (hasEmptyStateItem) {
                                    val isHydrating = timeline == null || timeline.timelineIncomplete
                                    item(
                                        key = if (isHydrating) "hydrating-timeline" else "empty-timeline",
                                        contentType = "empty_state",
                                    ) {
                                        Box(
                                            modifier = itemMeasureModifier,
                                            contentAlignment = Alignment.Center,
                                        ) {
                                            if (isHydrating) {
                                                Column(
                                                    modifier = Modifier
                                                        .fillMaxWidth()
                                                        .padding(vertical = 48.dp),
                                                    horizontalAlignment = Alignment.CenterHorizontally,
                                                    verticalArrangement = Arrangement.spacedBy(12.dp),
                                                ) {
                                                    CircularProgressIndicator(
                                                        modifier = Modifier.size(22.dp),
                                                        strokeWidth = 2.dp,
                                                        color = colors.textMuted,
                                                    )
                                                    Text(
                                                        text = skeinString(SkeinStr.timeline_loading_history),
                                                        color = colors.textMuted,
                                                        style = MaterialTheme.typography.bodySmall,
                                                    )
                                                }
                                            } else {
                                                SkeinEmptyState(
                                                    icon = Icons.Outlined.Forum,
                                                    title = skeinString(SkeinStr.timeline_empty),
                                                    mascot = SkeinMascot.Welcome,
                                                    mascotHeight = MASCOT_TIMELINE_HEIGHT_DP.dp,
                                                )
                                            }
                                        }
                                    }
                                }

                                if (showOlderHistoryHeader) {
                                    item(
                                        key = "hydrating-older-history",
                                        contentType = "hydrating_header",
                                    ) {
                                        Row(
                                            modifier = itemMeasureModifier.padding(vertical = 8.dp),
                                            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
                                            verticalAlignment = Alignment.CenterVertically,
                                        ) {
                                            CircularProgressIndicator(
                                                modifier = Modifier.size(14.dp),
                                                strokeWidth = 1.75.dp,
                                                color = colors.textMuted,
                                            )
                                            Text(
                                                text = skeinString(SkeinStr.timeline_loading_history),
                                                color = colors.textMuted,
                                                style = MaterialTheme.typography.bodySmall,
                                            )
                                        }
                                    }
                                }

                                itemsIndexed(
                                    items = lazyTimelineRows,
                                    key = { _, row -> row.key },
                                    contentType = { _, row -> row.contentType },
                                ) { rowIdx, row ->
                                    val logicalIdx = row.logicalItemIndex
                                    val item = row.item
                                    val rowTopSpacing = when {
                                        rowIdx == 0 && !showOlderHistoryHeader -> 0.dp
                                        row.sliceIndex == 0 -> 16.dp
                                        else -> row.topGapDp.dp
                                    }
                                    val rowOnLinkClick: (MarkdownLinkTarget) -> Unit = remember(
                                        onMarkdownLinkClick,
                                        jumpToMarkdownAnchor,
                                        logicalIdx,
                                    ) {
                                        { target ->
                                            if (target is MarkdownLinkTarget.AnchorLink) {
                                                jumpToMarkdownAnchor(target.slug, logicalIdx)
                                            } else {
                                                onMarkdownLinkClick(target)
                                            }
                                        }
                                    }
                                    Box(
                                        modifier = if (rowTopSpacing > 0.dp) {
                                            itemMeasureModifier.padding(top = rowTopSpacing)
                                        } else {
                                            itemMeasureModifier
                                        },
                                        contentAlignment = Alignment.TopStart,
                                    ) {
                                    when (item) {
                                        is TimelineDisplayItem.UserTurnItem -> {
                                            UserTurnBubbleCard(
                                                message = item.message,
                                                searchQuery = searchQuery,
                                                hostId = resolvedHostId,
                                                projectId = resolvedProjectId,
                                                worktreeId = currentWorktreeId,
                                                linkContext = markdownLinkContext,
                                                onLoadWorkspaceImage = loadWorkspaceImage,
                                                onOpenSession = { targetSid -> actions.onOpenThread(targetSid) },
                                                onInspectFileAttachment = onInspectUserAttachment,
                                                onInspectAnnotation = onInspectUserAnnotation,
                                            )
                                        }

                                        is TimelineDisplayItem.AssistantTurnBlock -> {
                                            val tailGrowthWindowStart = (lazyTimelineRows.lastIndex - 2).coerceAtLeast(0)
                                            val isTailGrowthRow = rowIdx >= tailGrowthWindowStart
                                            var tailRowHeightPx by remember(row.key) { mutableIntStateOf(-1) }
                                            val tailGrowthModifier = if (isTailGrowthRow) {
                                                Modifier.onSizeChanged { size ->
                                                    val prev = tailRowHeightPx
                                                    tailRowHeightPx = size.height
                                                    if (prev >= 0 && size.height > prev) {
                                                        autoScrollController.onBottomContentHeightIncreased(size.height - prev)
                                                    }
                                                }
                                            } else {
                                                Modifier
                                            }

                                            if (row.isMiddleSlice && row.slice != null) {
                                                MarkdownSliceContent(
                                                    slice = row.slice,
                                                    modifier = tailGrowthModifier.fillMaxWidth(),
                                                    linkContext = markdownLinkContext,
                                                    onLinkClick = rowOnLinkClick,
                                                    onLoadWorkspaceImage = loadWorkspaceImage,
                                                    imageCacheScopeKey = workspaceImageCacheScopeKey,
                                                    formatTableTSV = actions.onFormatTableTSV,
                                                    galleryRefs = emptyList(),
                                                    isStreaming = false,
                                                )
                                            } else if (!row.isFirstSlice && row.isLastSlice && row.slice != null) {
                                                val thoughtKey = item.key
                                                val metricsExpanded = expandedTurnMetrics[thoughtKey] ?: false
                                                AssistantTurnTailSlice(
                                                    block = item,
                                                    slice = row.slice,
                                                    segmentedDocument = row.segmentedDocument,
                                                    modifier = tailGrowthModifier,
                                                    linkContext = markdownLinkContext,
                                                    onLinkClick = rowOnLinkClick,
                                                    onOpenDiff = {
                                                        activePane = if (isGitProject) ThreadPane.DIFF else ThreadPane.ARTIFACTS
                                                    },
                                                    onLoadWorkspaceImage = loadWorkspaceImage,
                                                    imageCacheScopeKey = workspaceImageCacheScopeKey,
                                                    formatTableTSV = actions.onFormatTableTSV,
                                                    stripMarkdownToPlainText = actions.onStripMarkdownToPlainText,
                                                    extractMarkdownOutline = LocalProtocolRules::extractMarkdownOutline,
                                                    onOpenOutline = { headings ->
                                                        activeOutline = ActiveOutlineState(
                                                            itemIndex = logicalIdx,
                                                            headings = headings,
                                                        )
                                                    },
                                                    metricsExpanded = metricsExpanded,
                                                    onMetricsExpandedChange = { next ->
                                                        expandedTurnMetrics[thoughtKey] = next
                                                    },
                                                    isGitProject = isGitProject,
                                                )
                                            } else {
                                                val thoughtKey = item.key
                                                val thoughtExpanded = expandedThoughts[thoughtKey] ?: false
                                                val toolsExpanded = expandedTools[thoughtKey] ?: false
                                                val metricsExpanded = expandedTurnMetrics[thoughtKey] ?: false
                                                val turnItemExpandedMap = item.activitySummary.items.associate { actItem ->
                                                    actItem.id to (expandedActivityItems["$thoughtKey|${actItem.id}"] ?: false)
                                                }
                                                val prevPeer = renderableTimelineItems.getOrNull(logicalIdx - 1) as? TimelineDisplayItem.PeerMessageItem
                                                val coupledAbove = prevPeer != null && resolvePeerCoupling(
                                                    peerMsgId = prevPeer.peerMessage.id,
                                                    woke = prevPeer.wokeTurn,
                                                    nextIsAssistant = true,
                                                    nextTrigger = item.peerTrigger,
                                                    nextDone = !item.isStreaming,
                                                ).coupled
                                                AssistantTurnCard(
                                                    block = item,
                                                    thoughtExpanded = thoughtExpanded,
                                                    toolsExpanded = toolsExpanded,
                                                    expandedActivityItemIds = turnItemExpandedMap,
                                                    searchQuery = searchQuery,
                                                    modifier = tailGrowthModifier,
                                                    bgWaitingIds = bgWaitingIds,
                                                    activeBgTools = activeBgTools,
                                                    linkContext = markdownLinkContext,
                                                    onLinkClick = rowOnLinkClick,
                                                    peerPresences = uiState.peerPresences,
                                                    sessions = uiState.sessions,
                                                    coupledAbove = coupledAbove,
                                                    coupledAboveKind = if (coupledAbove) prevPeer?.peerMessage?.kind.orEmpty() else "",
                                                    onToggleThought = { expandedThoughts[thoughtKey] = !thoughtExpanded },
                                                    onToggleTools = { expandedTools[thoughtKey] = !toolsExpanded },
                                                    onToggleActivityItem = { itemId ->
                                                        val key = "$thoughtKey|$itemId"
                                                        expandedActivityItems[key] = !(expandedActivityItems[key] ?: false)
                                                    },
                                                    onInspectActivityItem = { itemId ->
                                                        expandedTools[thoughtKey] = true
                                                        expandedActivityItems["$thoughtKey|$itemId"] = true
                                                    },
                                                    onOpenDiff = {
                                                        activePane = if (isGitProject) ThreadPane.DIFF else ThreadPane.ARTIFACTS
                                                    },
                                                    onLoadWorkspaceImage = loadWorkspaceImage,
                                                    imageCacheScopeKey = workspaceImageCacheScopeKey,
                                                    formatTableTSV = actions.onFormatTableTSV,
                                                    stripMarkdownToPlainText = actions.onStripMarkdownToPlainText,
                                                    extractMarkdownOutline = LocalProtocolRules::extractMarkdownOutline,
                                                    onOpenOutline = { headings ->
                                                        activeOutline = ActiveOutlineState(
                                                            itemIndex = logicalIdx,
                                                            headings = headings,
                                                        )
                                                    },
                                                    onOpenChildSession = { childSid -> actions.onOpenThread(childSid) },
                                                    metricsExpanded = metricsExpanded,
                                                    onMetricsExpandedChange = { next ->
                                                        expandedTurnMetrics[thoughtKey] = next
                                                    },
                                                    slice = row.slice,
                                                    segmentedDocument = row.segmentedDocument,
                                                    isLastSlice = row.isLastSlice,
                                                    isGitProject = isGitProject,
                                                )
                                            }
                                        }

                                        is TimelineDisplayItem.SystemMessageItem -> {
                                            SystemTurnCard(
                                                message = item.message,
                                                searchQuery = searchQuery,
                                                linkContext = markdownLinkContext,
                                                onLinkClick = rowOnLinkClick,
                                                onLoadWorkspaceImage = loadWorkspaceImage,
                                                imageCacheScopeKey = workspaceImageCacheScopeKey,
                                            )
                                        }

                                        is TimelineDisplayItem.PeerMessageItem -> {
                                            val nextAssistant = renderableTimelineItems.getOrNull(logicalIdx + 1) as? TimelineDisplayItem.AssistantTurnBlock
                                            val coupling = resolvePeerCoupling(
                                                peerMsgId = item.peerMessage.id,
                                                woke = item.wokeTurn,
                                                nextIsAssistant = nextAssistant != null,
                                                nextTrigger = nextAssistant?.peerTrigger,
                                                nextDone = !(nextAssistant?.isStreaming ?: false),
                                            )
                                            PeerCard(
                                                message = item.peerMessage,
                                                currentSessionId = sid,
                                                sessions = uiState.sessions,
                                                peerPresences = uiState.peerPresences,
                                                onJumpToSession = { targetSid -> actions.onOpenThread(targetSid) },
                                                searchQuery = searchQuery,
                                                wokeTurn = item.wokeTurn,
                                                steeredTurn = item.steeredTurn,
                                                replyToSender = item.replyToSender,
                                                replyToSenderSessionId = item.replyToSenderSessionId,
                                                replyToPreview = item.replyToPreview,
                                                linkContext = markdownLinkContext,
                                                onLinkClick = rowOnLinkClick,
                                                onLoadWorkspaceImage = loadWorkspaceImage,
                                                imageCacheScopeKey = workspaceImageCacheScopeKey,
                                                coupledBelow = coupling.coupled,
                                                coupledLive = coupling.live,
                                                expanded = expandedPeerKeys[item.key] ?: false,
                                                onExpandedChange = { expandedPeerKeys[item.key] = it },
                                                allPeerMessages = peerTimelineMessages,
                                                repliesSummary = peerRepliesByParent[item.peerMessage.id.trim()],
                                                onJumpToPeerMessage = jumpToPeerMessage,
                                                isGitProject = isGitProject,
                                            )
                                        }

                                        is TimelineDisplayItem.OptimisticTurnItem -> {
                                            OptimisticBubbleCard(
                                                message = item.optimistic,
                                                onRetry = { actions.onRetryOptimistic(item.optimistic.clientMsgId) },
                                                onDismiss = { actions.onDismissOptimistic(item.optimistic.clientMsgId) },
                                                searchQuery = searchQuery,
                                                hostId = resolvedHostId,
                                                projectId = resolvedProjectId,
                                                worktreeId = currentWorktreeId,
                                                linkContext = markdownLinkContext,
                                                onLoadWorkspaceImage = loadWorkspaceImage,
                                                onOpenSession = { targetSid -> actions.onOpenThread(targetSid) },
                                                onInspectFileAttachment = onInspectUserAttachment,
                                                onInspectAnnotation = onInspectUserAnnotation,
                                            )
                                        }

                                        is TimelineDisplayItem.SessionErrorItem -> {
                                            SessionErrorTrayCard(
                                                payload = item.payload,
                                                onOpenModelHarnessPicker = {
                                                    activeSheet = ActiveComposerSheet.MODEL_EFFORT
                                                },
                                                onDismiss = { actions.onDismissSessionError(sid) },
                                            )
                                        }
                                    }
                                    }
                                }

                                if (lazyTimelineRows.isNotEmpty() || bottomLiveStatus.active) {
                                    val anchorTopSpacing = if (hasEmptyStateItem || showOlderHistoryHeader || lazyTimelineRows.isNotEmpty()) {
                                        16.dp
                                    } else {
                                        0.dp
                                    }
                                    item(
                                        key = TIMELINE_BOTTOM_ANCHOR_KEY,
                                        contentType = "bottom_anchor",
                                    ) {
                                        Box(
                                            modifier = if (anchorTopSpacing > 0.dp) {
                                                itemMeasureModifier.padding(top = anchorTopSpacing)
                                            } else {
                                                itemMeasureModifier
                                            },
                                        ) {
                                            Spacer(modifier = Modifier.height(1.dp))
                                            TimelineLiveStatusBar(
                                                status = bottomLiveStatus,
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .padding(top = 2.dp, bottom = 4.dp)
                                                    .defaultMinSize(minHeight = 20.dp),
                                            )
                                        }
                                    }
                                }
                            }

                            // Soft bottom gradient scrim (melts transcript cleanly under composer)
                            SkeinBottomGradientScrim(
                                height = composerDockHeight,
                                fadeHeight = 44.dp,
                                color = chatCanvasBg,
                            )

                            // Jump-to-latest circular FAB
                            androidx.compose.animation.AnimatedVisibility(
                                visible = showJumpToBottom,
                                enter = SkeinMotion.scaleFadeEnter(reducedMotion, initialScale = 0.84f),
                                exit = SkeinMotion.scaleFadeExit(reducedMotion, targetScale = 0.84f),
                                modifier = Modifier
                                    .align(Alignment.BottomCenter)
                                    .padding(bottom = composerDockHeight + 12.dp),
                            ) {
                                SkeinTonalCircleButton(
                                    icon = Icons.Outlined.ArrowDownward,
                                    contentDescription = skeinString(SkeinStr.timeline_jump_latest_cd),
                                    onClick = { autoScrollController.jumpToBottom(coroutineScope) },
                                    size = 36.dp,
                                    iconSize = 17.dp,
                                    containerColor = SkeinTheme.elevatedBg,
                                    contentColor = colors.text,
                                )
                            }

                            // Telescoping Trays + Isolated Composer Input Dock
                            val modifiedFileSet = remember(isGitProject, sessionDiff) {
                                if (isGitProject) sessionDiff?.files?.map { it.path }?.toSet().orEmpty() else emptySet()
                            }
                            val effectiveCommands = uiState.sessionCommands[sid].orEmpty()

                            val isPlanMode = session.accessMode == ProtocolConstants.ACCESS_PLAN
                            val effectiveBaseAccess = if (isPlanMode) {
                                uiState.nonPlanAccessModeBySession[sid]
                                    ?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                                    ?: uiState.defaultAccessMode.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                                    ?: ProtocolConstants.ACCESS_FULL_AUTO
                            } else {
                                session.accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO }
                            }

                            val sessionContextUsage = remember(
                                session.harness,
                                session.model,
                                resolvedHostState?.harnesses,
                                timelineContentFingerprint,
                                isTurnActive,
                            ) {
                                ContextWindowFallback.computeSessionContextUsage(
                                    harness = session.harness,
                                    modelId = session.model,
                                    harnesses = resolvedHostState?.harnesses.orEmpty(),
                                    timeline = timeline,
                                    isRunning = isTurnActive,
                                )
                            }

                            val composerAttachmentsSnapshot = composerAttachments.toList()
                            val lightweightMentionLookup = remember(
                                projectSessions,
                                sid,
                                resolvedProjectId,
                                resolvedHostState?.roles,
                                composerAttachmentsSnapshot,
                            ) {
                                buildComposerMentionLookup(
                                    sessions = projectSessions,
                                    roles = resolvedHostState?.roles.orEmpty(),
                                    worktreeFiles = emptyList(),
                                    modifiedFiles = emptySet(),
                                    attachments = composerAttachmentsSnapshot,
                                    currentSessionId = sid,
                                    projectId = resolvedProjectId,
                                )
                            }
                            val composerMentionLookup by produceState(
                                initialValue = lightweightMentionLookup,
                                key1 = lightweightMentionLookup,
                                key2 = effectiveWorktreeFiles,
                                key3 = modifiedFileSet,
                            ) {
                                if (effectiveWorktreeFiles.isEmpty() && modifiedFileSet.isEmpty()) {
                                    value = lightweightMentionLookup
                                    return@produceState
                                }
                                value = withContext(Dispatchers.Default) {
                                    buildComposerMentionLookup(
                                        sessions = projectSessions,
                                        roles = resolvedHostState?.roles.orEmpty(),
                                        worktreeFiles = effectiveWorktreeFiles,
                                        modifiedFiles = modifiedFileSet,
                                        attachments = composerAttachmentsSnapshot,
                                        currentSessionId = sid,
                                        projectId = resolvedProjectId,
                                    )
                                }
                            }

                            Column(
                                modifier = Modifier
                                    .align(Alignment.BottomCenter)
                                    .then(
                                        if (uiState.wideReadingMode) {
                                            Modifier.fillMaxWidth()
                                        } else {
                                            Modifier
                                                .fillMaxWidth()
                                                .widthIn(max = SkeinTokens.ProseMaxWidth)
                                        },
                                    )
                                    .onSizeChanged {
                                        val nextDp = with(density) { it.height.toDp() }
                                        if (abs(nextDp.value - composerDockHeight.value) >= 1f) {
                                            composerDockHeight = nextDp
                                        }
                                    }
                                    .imePadding()
                                    .navigationBarsPadding()
                                    .padding(bottom = 8.dp),
                            ) {
                                TelescopingTraysStack(
                                    sessionId = sid,
                                    planSteps = planSteps,
                                    activeSubagents = activeSubagents,
                                    backgroundSubagents = session.backgroundSubagents,
                                    backgroundTools = session.backgroundTools,
                                    backgroundActivities = session.backgroundActivities,
                                    sessionStatus = session.status,
                                    isArchived = session.archived,
                                    onStopBackgroundWait = { actions.onCancelTurn(sid) },
                                    queuedTurns = timeline?.queuedTurns.orEmpty(),
                                    lastError = timeline?.lastError,
                                    pendingApproval = pendingApproval,
                                    pendingApprovalCount = pendingApprovals.size,
                                    approvalBoundary = approvalBoundary,
                                    isHostSyncing = isHostSyncing,
                                    syncProgressLabel = uiState.syncProgressLabelArg,
                                    canSteer = session.capabilities.canSteer,
                                    isRunning = isTurnActive,
                                    supportsCancel = session.capabilities.supportsCancel,
                                    onOpenPlanTab = { activePane = ThreadPane.PLAN },
                                    onInspectSubagent = { childSid -> actions.onOpenThread(childSid) },
                                    onLocateSubagent = { subagent ->
                                        val located = locateSubagentBlockInTimeline(renderableTimelineItems, subagent)
                                        if (located != null) {
                                            val (targetIdx, targetItemId) = located
                                            val block = renderableTimelineItems[targetIdx] as? TimelineDisplayItem.AssistantTurnBlock
                                            if (block != null) {
                                                threadUiState.expandedTools[block.key] = true
                                                threadUiState.expandedActivityItems["${block.key}|$targetItemId"] = true
                                            }
                                            val targetRowIdx = latestVirtualizedTimeline.firstRowIndexForLogicalItem(targetIdx)
                                            if (targetRowIdx >= 0) {
                                                autoScrollController.disengageAutoFollow()
                                                coroutineScope.launch {
                                                    listState.animateScrollToItem(timelineHeaderItemCount + targetRowIdx)
                                                }
                                            }
                                        }
                                    },
                                    onPromoteQueuedTurn = { qid ->
                                        autoScrollController.onUserMessageSubmitted()
                                        actions.onPromoteQueuedTurn(sid, qid)
                                    },
                                    onDequeueTurn = { qid -> actions.onDequeueTurn(sid, qid) },
                                    onApproveOnce = { req ->
                                        actions.onRespondApproval(req, ProtocolConstants.DECISION_APPROVE_ONCE)
                                    },
                                    onApproveSession = { req ->
                                        actions.onRespondApproval(req, ProtocolConstants.DECISION_APPROVE_SESSION)
                                    },
                                    onDenyApproval = { req ->
                                        actions.onRespondApproval(req, ProtocolConstants.DECISION_DENY)
                                    },
                                    onRespondQuestion = { req, answers, cancelled ->
                                        threadUiState.questionDrafts.remove(req.approvalId)
                                        actions.onRespondQuestion(req, answers, cancelled)
                                    },
                                    linkContext = markdownLinkContext,
                                    onLinkClick = onMarkdownLinkClick,
                                    onLoadWorkspaceImage = loadWorkspaceImage,
                                    imageCacheScopeKey = workspaceImageCacheScopeKey,
                                    recentArtifactPaths = recentArtifactPaths,
                                    onPreviewArtifactPath = if (resolvedHostId.isNotBlank()) {
                                        { targetPath -> previewArtifactPath = targetPath }
                                    } else {
                                        null
                                    },
                                    onOpenModelHarnessPicker = {
                                        activeSheet = ActiveComposerSheet.MODEL_EFFORT
                                    },
                                    onDismissSessionError = {
                                        actions.onDismissSessionError(sid)
                                    },
                                    questionDrafts = threadUiState.questionDrafts,
                                    subagentsTrayExpanded = threadUiState.subagentsTrayExpanded,
                                    onSubagentsTrayExpandedChange = { next ->
                                        threadUiState.subagentsTrayExpanded = next
                                    },
                                    isGitProject = isGitProject,
                                )

                                ThreadComposerInputDock(
                                    session = session,
                                    sid = sid,
                                    timeline = timeline,
                                    resolvedProjectId = resolvedProjectId,
                                    hostName = hostName,
                                    hostPhase = resolvedHostState?.phase.orEmpty(),
                                    projectName = projectName,
                                    isGitProject = isGitProject,
                                    liveBranch = liveBranch,
                                    targetMergeBranch = targetMergeBranch,
                                    composerWorktreeBusy = composerWorktreeBusy,
                                    composerWorktreeCreating = composerWorktreeCreating,
                                    composerWorktreeBusyBranch = composerWorktreeBusyBranch,
                                    isTurnActive = isTurnActive,
                                    effectiveBaseAccess = effectiveBaseAccess,
                                    isPlanMode = isPlanMode,
                                    sessionContextUsage = sessionContextUsage,
                                    composerMentionLookup = composerMentionLookup,
                                    effectiveWorktreeFiles = effectiveWorktreeFiles,
                                    modifiedFileSet = modifiedFileSet,
                                    effectiveCommands = effectiveCommands,
                                    projectSessions = projectSessions,
                                    peerPresences = uiState.peerPresences,
                                    projectWorktrees = projectWorktrees,
                                    roles = resolvedHostState?.roles.orEmpty(),
                                    onEnsureRolesLoaded = { ensureHostRolesLoaded(forceAttempt = true) },
                                    composerValueState = composerValueState,
                                    composerExternalEditSeqState = composerExternalEditSeqState,
                                    composerAttachments = composerAttachments,
                                    attachmentError = attachmentError,
                                    dismissedAutocompleteText = dismissedAutocompleteText,
                                    onDismissedAutocompleteChange = { dismissedAutocompleteText = it },
                                    composerExpanded = composerExpanded,
                                    onComposerExpandedChange = { composerExpanded = it },
                                    hasActiveSheet = activeSheet != ActiveComposerSheet.NONE,
                                    syncComposerDraft = { nextText, nextAtts ->
                                        syncComposerDraft(nextText, nextAtts)
                                    },
                                    scheduleDebouncedDraftTextSync = ::scheduleDebouncedDraftTextSync,
                                    flushUnsyncedDraftText = ::flushUnsyncedDraftText,
                                    cancelPendingDraftSync = ::cancelPendingDraftSync,
                                    onClearAttachmentError = { attachmentError = null },
                                    onAppendPickedAttachments = ::appendPickedAttachments,
                                    onSetAttachmentError = { attachmentError = it },
                                    onOpenAttachSheet = {
                                        focusManager.clearFocus()
                                        activeSheet = ActiveComposerSheet.ATTACH
                                    },
                                    onSubmitMessage = { trimmed, atts ->
                                        focusManager.clearFocus(force = true)
                                        keyboardController?.hide()
                                        autoScrollController.onUserMessageSubmitted()
                                        actions.onSubmitComposerMessage(sid, trimmed, atts)
                                    },
                                    onInterruptAndSend = { trimmed, atts ->
                                        focusManager.clearFocus(force = true)
                                        keyboardController?.hide()
                                        autoScrollController.onUserMessageSubmitted()
                                        actions.onInterruptAndSend(sid, trimmed, atts)
                                    },
                                    onQueueTurn = { trimmed, atts ->
                                        focusManager.clearFocus(force = true)
                                        keyboardController?.hide()
                                        autoScrollController.onUserMessageSubmitted()
                                        actions.onQueueTurn(sid, trimmed, atts)
                                    },
                                    onStopTurn = { actions.onCancelTurn(sid) },
                                    onRecordTyping = actions.onRecordComposerTyping,
                                    onOpenAccessSheet = {
                                        focusManager.clearFocus()
                                        activeSheet = ActiveComposerSheet.ACCESS_PLAN
                                    },
                                    onOpenWhereSheet = {
                                        if (isGitProject && !uiState.worktreeMoveInFlight) {
                                            focusManager.clearFocus()
                                            actions.onDismissWorktreeMoveError()
                                            if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
                                                actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
                                                actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
                                            }
                                            activeSheet = ActiveComposerSheet.WHERE
                                        }
                                    },
                                    onOpenModelSheet = {
                                        focusManager.clearFocus()
                                        actions.onClearModelRefreshError()
                                        actions.onDismissModelSwitchError()
                                        activeSheet = ActiveComposerSheet.MODEL_EFFORT
                                    },
                                )
                            }
                        }
                    }

                    ThreadPane.ARTIFACTS -> {
                        ArtifactsPane(
                            sessionId = sid,
                            uiState = uiState,
                            actions = actions,
                        )
                    }

                    ThreadPane.DIFF -> {
                        DiffReviewPane(
                            sessionId = sid,
                            uiState = uiState,
                            actions = actions,
                            selectedFilePath = selectedDiffFile,
                            onSelectFilePath = { selectedDiffFile = it },
                            collapsedFiles = threadUiState.diffCollapsedFiles,
                        )
                    }

                    ThreadPane.FILES -> {
                        FilesTreePane(
                            sessionId = sid,
                            uiState = uiState,
                            actions = actions,
                            onOpenFileInDiff = { path ->
                                selectedDiffFile = path
                                if (ThreadPane.DIFF in visiblePanes) {
                                    activePane = ThreadPane.DIFF
                                }
                            },
                            onOpenBinaryArtifact = { stat ->
                                previewArtifactPath = stat.path
                            },
                        )
                    }

                    ThreadPane.PLAN -> {
                        EditablePlanPane(
                            sessionId = sid,
                            uiState = uiState,
                            actions = actions,
                        )
                    }
                }
            }
        } else {
            // Draft Project Mode (sessionId == null)
            DraftWorkspaceContent(
                draft = draft,
                harnesses = resolvedHostState?.harnesses.orEmpty(),
                roles = resolvedHostState?.roles.orEmpty(),
                onEnsureRolesLoaded = { ensureHostRolesLoaded(forceAttempt = true) },
                projectName = projectName,
                hostName = hostName,
                hostPhase = resolvedHostState?.phase.orEmpty(),
                isGitProject = isGitProject,
                isMovingWorktree = composerWorktreeBusy,
                isCreatingWorktree = composerWorktreeCreating,
                movingBranchLabel = composerWorktreeBusyBranch,
                branchLabel = if (isGitProject) {
                    liveBranch.ifBlank { targetMergeBranch }
                } else {
                    ""
                },
                hasProjects = uiState.projects.isNotEmpty(),
                draftContextKey = composerContextKey,
                composerExternalEditSeq = composerExternalEditSeqState.longValue,
                composerValue = composerValueState.value,
                attachments = composerAttachments,
                attachmentError = attachmentError,
                worktreeFiles = uiState.worktreeFiles[currentWorktreeId].orEmpty(),
                projectSessions = projectSessions,
                projectId = resolvedProjectId,
                peerPresences = uiState.peerPresences,
                worktrees = projectWorktrees,
                dismissedAutocompleteText = dismissedAutocompleteText,
                onDismissAutocomplete = { dismissedAutocompleteText = composerValueState.value.text },
                onInputFocusLost = ::flushUnsyncedDraftText,
                onValueChange = { next ->
                    val textChanged = next.text != composerValueState.value.text
                    composerValueState.value = next
                    if (textChanged) {
                        dismissedAutocompleteText = null
                        scheduleDebouncedDraftTextSync()
                    }
                },
                onAddAttachment = { filePath ->
                    if (composerAttachments.none {
                        it.kind.equals(ProtocolConstants.ATTACHMENT_FILE, ignoreCase = true) &&
                            it.path == filePath
                    }) {
                        val att = ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = filePath)
                        composerAttachments.add(att)
                        syncComposerDraft(nextAttachments = composerAttachments.toList())
                    }
                },
                onAddSessionAttachment = { targetSession ->
                    if (composerAttachments.none {
                        it.kind.equals(ProtocolConstants.ATTACHMENT_SESSION, ignoreCase = true) &&
                            it.path == targetSession.id
                    }) {
                        composerAttachments.add(
                            ContextAttachment(
                                kind = ProtocolConstants.ATTACHMENT_SESSION,
                                path = targetSession.id,
                                content = targetSession.title.trim().ifEmpty { targetSession.id },
                            ),
                        )
                        syncComposerDraft(nextAttachments = composerAttachments.toList())
                    }
                },
                onRemoveAttachment = { att ->
                    val removedOrdinal = imageAttachmentOrdinal(composerAttachments.toList(), att)
                    composerAttachments.remove(att)
                    if (removedOrdinal > 0) {
                        val updated = removeImageMentionAndRenumber(
                            value = composerValueState.value,
                            removedOrdinal = removedOrdinal,
                        )
                        if (updated.text != composerValueState.value.text) {
                            dismissedAutocompleteText = null
                        }
                        composerValueState.value = updated
                        composerExternalEditSeqState.longValue++
                        syncComposerDraft(nextText = updated.text, nextAttachments = composerAttachments.toList())
                    } else {
                        syncComposerDraft(nextAttachments = composerAttachments.toList())
                    }
                },
                onDismissAttachmentError = { attachmentError = null },
                onPasteAttachments = ::appendPickedAttachments,
                onAttachmentError = { message -> attachmentError = message },
                onOpenAttachSheet = {
                    focusManager.clearFocus()
                    activeSheet = ActiveComposerSheet.ATTACH
                },
                onSubmitDraft = {
                    val trimmed = composerValueState.value.text.trim()
                    if (trimmed.isNotEmpty() || composerAttachments.isNotEmpty()) {
                        focusManager.clearFocus(force = true)
                        keyboardController?.hide()
                        val atts = mergeComposerMentionAttachments(
                            text = trimmed,
                            existing = composerAttachments.toList(),
                            worktreeFiles = uiState.worktreeFiles[currentWorktreeId].orEmpty(),
                            roles = resolvedHostState?.roles.orEmpty(),
                        )
                        val effectivePrompt = trimmed.ifEmpty {
                            atts.joinToString(" ") { att ->
                                when {
                                    att.kind.equals(ProtocolConstants.ATTACHMENT_SESSION, ignoreCase = true) ->
                                        "@${att.content.trim().ifEmpty { att.path }}"
                                    att.kind.equals(ProtocolConstants.CONTEXT_ATTACHMENT_ROLE, ignoreCase = true) ->
                                        "@${ModelRoleRules.canonicalRoleName(att.path).ifEmpty { att.path.trim() }}"
                                    else -> {
                                        val base = mentionPathDisplayBase(att.path).ifBlank { att.path }
                                        "@$base"
                                    }
                                }
                            }
                        }
                        if (draft == null && resolvedProject != null) {
                            actions.onStartDraftSession(resolvedProject.hostId, resolvedProject.id, currentWorktreeId)
                        }
                        actions.onSubmitDraftSession(effectivePrompt, atts)
                        cancelPendingDraftSync()
                        composerValueState.value = TextFieldValue("")
                        composerExternalEditSeqState.longValue++
                        composerAttachments.clear()
                        attachmentError = null
                        composerExpanded = false
                    }
                },
                composerExpanded = composerExpanded,
                onComposerExpandedChange = { composerExpanded = it },
                hasActiveSheet = activeSheet != ActiveComposerSheet.NONE,
                onTypingActivity = actions.onRecordComposerTyping,
                onOpenProjectModal = {
                    flushUnsyncedDraftText()
                    actions.onOpenProjectModal()
                },
                onOpenAccessSheet = {
                    focusManager.clearFocus()
                    activeSheet = ActiveComposerSheet.ACCESS_PLAN
                },
                onOpenWhereSheet = {
                    if (isGitProject && !composerWorktreeBusy) {
                        focusManager.clearFocus()
                        actions.onDismissWorktreeMoveError()
                        if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
                            actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
                            actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
                        }
                        activeSheet = ActiveComposerSheet.WHERE
                    }
                },
                onOpenModelSheet = {
                    focusManager.clearFocus()
                    actions.onClearModelRefreshError()
                    actions.onDismissModelSwitchError()
                    activeSheet = ActiveComposerSheet.MODEL_EFFORT
                },
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
            )
        }
        }
    }

    // -------------------------------------------------------------------------
    // BottomSheets (Zero-Bounce Opaque Modals)
    // -------------------------------------------------------------------------

    when (activeSheet) {
        ActiveComposerSheet.ATTACH -> {
            ComposerAttachSheet(
                isDraftMode = isDraftMode,
                onUploadImage = { attachmentPicker.launchImagePicker() },
                onUploadFile = { attachmentPicker.launchFilePicker() },
                onPasteClipboard = {
                    coroutineScope.launch {
                        val res = clipboard.pasteAttachments(currentLocale)
                        if (res.attachments.isNotEmpty()) {
                            appendPickedAttachments(res.attachments)
                            if (res.errorMessage != null) {
                                attachmentError = res.errorMessage
                            }
                        } else if (res.errorMessage != null) {
                            attachmentError = res.errorMessage
                        } else {
                            attachmentError = skeinString(currentLocale, SkeinStr.composer_clipboard_no_image)
                        }
                    }
                },
                onInsertAtMention = {
                    ensureHostRolesLoaded(forceAttempt = true)
                    if (resolvedHostId.isNotBlank() && currentWorktreeId.isNotBlank()) {
                        actions.onRefreshWorktreeFiles(resolvedHostId, currentWorktreeId, "")
                    }
                    if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
                        actions.onRefreshPeers(resolvedHostId, resolvedProjectId)
                    }
                    val updated = insertAtMentionTokenValue(composerValueState.value)
                    composerValueState.value = updated
                    composerExternalEditSeqState.longValue++
                    dismissedAutocompleteText = null
                    composerExpanded = true
                    syncComposerDraft(nextText = updated.text)
                },
                onInsertSlashCommand = {
                    if (session != null) {
                        actions.onRefreshSessionCommands(session.id)
                        val updated = insertSlashCommandTokenValue(composerValueState.value)
                        composerValueState.value = updated
                        composerExternalEditSeqState.longValue++
                        dismissedAutocompleteText = null
                        composerExpanded = true
                        syncComposerDraft(nextText = updated.text)
                    }
                },
                onDismiss = { activeSheet = ActiveComposerSheet.NONE },
            )
        }

        ActiveComposerSheet.ACCESS_PLAN -> {
            val currentMode = session?.accessMode ?: draft?.accessMode ?: uiState.defaultAccessMode
            val isPlan = currentMode == ProtocolConstants.ACCESS_PLAN
            val baseMode = if (isPlan) {
                if (session != null) {
                    uiState.nonPlanAccessModeBySession[session.id]
                        ?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                        ?: uiState.defaultAccessMode.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                        ?: ProtocolConstants.ACCESS_FULL_AUTO
                } else {
                    draft?.nonPlanAccessMode?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
                        ?: ProtocolConstants.ACCESS_FULL_AUTO
                }
            } else {
                currentMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO }
            }

            AccessAndPlanSheet(
                effectiveBaseMode = baseMode,
                isPlanMode = isPlan,
                onSelectBaseMode = { mode ->
                    if (session != null) {
                        actions.onSetSessionAccessMode(session.id, mode)
                    } else {
                        actions.onUpdateDraftSession { d ->
                            d.copy(accessMode = mode, nonPlanAccessMode = mode)
                        }
                    }
                },
                onTogglePlanMode = {
                    if (session != null) {
                        actions.onTogglePlanMode(session.id)
                    } else {
                        actions.onToggleDraftPlanMode()
                    }
                },
                onDismiss = { activeSheet = ActiveComposerSheet.NONE },
            )
        }

        ActiveComposerSheet.WHERE -> {
            if (isGitProject) {
                WhereWorktreeSheet(
                    hostName = hostName,
                    projectName = projectName,
                    currentWorktreeId = currentWorktreeId,
                    isDraftCreateWorktree = isDraftMode && (draft?.createWorktree == true),
                    worktrees = projectWorktrees,
                    branches = projectBranches,
                    sessionsInProject = projectSessions,
                    isGitProject = isGitProject,
                    draftWorktreeBranch = if (isDraftMode && draft?.createWorktree == true) draft.branch else "",
                    baseBranch = targetMergeBranch,
                    isDraftMode = isDraftMode,
                    isMovingWorktree = uiState.worktreeMoveInFlight,
                    isCreatingWorktree = uiState.worktreeMoveCreating,
                    movingTargetBranch = uiState.worktreeMoveTargetBranch,
                    moveError = uiState.worktreeMoveError,
                    moveCompletedSeq = uiState.worktreeMoveCompletedSeq,
                    onDismissMoveError = actions.onDismissWorktreeMoveError,
                    onSelectWorktree = { wt ->
                        if (session != null) {
                            actions.onMoveSessionWorktree(session.id, wt.id, "", "", false)
                        } else {
                            actions.onUpdateDraftSession { d ->
                                d.copy(
                                    worktreeId = wt.id,
                                    branch = wt.branch.ifBlank { wt.name },
                                    createWorktree = false,
                                )
                            }
                        }
                    },
                    onCreateFromBranch = { branchName ->
                        if (session != null) {
                            actions.onMoveSessionWorktree(session.id, "", branchName, branchName, true)
                        } else {
                            actions.onUpdateDraftSession { d ->
                                d.copy(
                                    worktreeId = "",
                                    branch = branchName,
                                    baseBranch = branchName,
                                    createWorktree = true,
                                )
                            }
                        }
                    },
                    onCreateIsolatedWorktree = { namedBranch ->
                        val base = resolvedProject?.defaultBranch.orEmpty().ifBlank { "main" }
                        if (session != null) {
                            actions.onMoveSessionWorktree(session.id, "", namedBranch, base, true)
                        } else {
                            actions.onUpdateDraftSession { d ->
                                d.copy(
                                    worktreeId = "",
                                    branch = namedBranch,
                                    baseBranch = base,
                                    createWorktree = true,
                                )
                            }
                        }
                    },
                    onRefresh = {
                        if (resolvedHostId.isNotBlank() && resolvedProjectId.isNotBlank()) {
                            actions.onRefreshWorktrees(resolvedHostId, resolvedProjectId)
                            if (isGitProject) {
                                actions.onRefreshBranches(resolvedHostId, resolvedProjectId)
                            }
                        }
                    },
                    onDismiss = {
                        actions.onDismissWorktreeMoveError()
                        activeSheet = ActiveComposerSheet.NONE
                    },
                )
            } else {
                activeSheet = ActiveComposerSheet.NONE
            }
        }

        ActiveComposerSheet.MODEL_EFFORT -> {
            val curHarness = session?.harness ?: draft?.harness ?: uiState.defaultHarness
            val curModel = session?.model ?: draft?.model.orEmpty()
            val curEffort = session?.reasoningEffort ?: draft?.reasoningEffort.orEmpty()
            val isHostConnected = resolvedHostState?.let { it.isLive || it.host.connected } ?: false

            ModelEffortHarnessSheet(
                harnesses = resolvedHostState?.harnesses.orEmpty(),
                currentHarness = curHarness,
                currentModelId = curModel,
                currentEffort = curEffort,
                starredModels = uiState.starredModels,
                onSelectModel = { targetHarness, modelId, effort ->
                    if (session != null) {
                        if (targetHarness.equals(session.harness, ignoreCase = true)) {
                            actions.onSetSessionModel(session.id, modelId, effort)
                        } else {
                            actions.onSetSessionHarness(session.id, targetHarness, modelId, effort)
                        }
                    } else {
                        actions.onUpdateDraftSession { d ->
                            d.copy(
                                harness = targetHarness,
                                model = modelId,
                                reasoningEffort = effort,
                            )
                        }
                    }
                },
                onSelectEffort = { effort ->
                    if (session != null) {
                        actions.onSetSessionModel(session.id, session.model, effort)
                    } else {
                        actions.onUpdateDraftSession { d -> d.copy(reasoningEffort = effort) }
                    }
                },
                onToggleStarredModel = actions.onToggleStarredModel,
                onRefreshModels = { h, force ->
                    if (resolvedHostId.isNotBlank()) {
                        actions.onRefreshHarnessModels(resolvedHostId, h, force)
                    }
                },
                onDismiss = {
                    actions.onClearModelRefreshError()
                    actions.onDismissModelSwitchError()
                    activeSheet = ActiveComposerSheet.NONE
                },
                hostId = resolvedHostId,
                hostName = hostName,
                isHostConnected = isHostConnected,
                isDraftMode = isDraftMode,
                isSwitchingModel = uiState.modelSwitchInFlight,
                switchError = uiState.modelSwitchError,
                switchCompletedSeq = uiState.modelSwitchCompletedSeq,
                switchLastEffortsCount = uiState.modelSwitchLastEffortsCount,
                onDismissSwitchError = actions.onDismissModelSwitchError,
                isRefreshingForHarness = { h -> uiState.isRefreshingModels(resolvedHostId, h) },
                refreshError = uiState.modelRefreshError,
                onDismissRefreshError = actions.onClearModelRefreshError,
            )
        }

        ActiveComposerSheet.NONE -> Unit
    }

    // -------------------------------------------------------------------------
    // Session Overflow & Commit/Merge Modals
    // -------------------------------------------------------------------------

    if (session != null) {
        when (activeModal) {
            ActiveSessionModal.COMMIT_MERGE -> {
                if (isGitProject) {
                    CommitMergeSheet(
                        session = session,
                        projectName = projectName,
                        sourceBranch = liveBranch,
                        targetBranch = targetMergeBranch,
                        conflictFiles = uiState.commitConflictFiles,
                        isSyncing = isHostSyncing,
                        onMerge = { strategy, commitMsg ->
                            actions.onMergeWorktree(
                                session.hostId,
                                session.projectId,
                                session.worktreeId,
                                liveBranch,
                                targetMergeBranch,
                                strategy,
                                commitMsg,
                            )
                        },
                        onAskAgentToResolveConflicts = { conflicts ->
                            actions.onAskAgentToResolveConflicts(session.id, conflicts)
                        },
                        onClearConflicts = actions.onClearCommitConflicts,
                        onDismiss = { activeModal = ActiveSessionModal.NONE },
                    )
                } else {
                    activeModal = ActiveSessionModal.NONE
                }
            }

            ActiveSessionModal.HANDOFF -> {
                HandoffPreviewSheet(
                    session = session,
                    harnesses = resolvedHostState?.harnesses.orEmpty(),
                    preview = uiState.handoffPreview,
                    onRequestPreview = { target -> actions.onPreviewSessionHandoff(session.id, target) },
                    onSwitchHarness = { target, modelId, effort ->
                        actions.onSetSessionHarness(session.id, target, modelId, effort)
                    },
                    onDismiss = {
                        actions.onClearHandoffPreview()
                        activeModal = ActiveSessionModal.NONE
                    },
                )
            }

            ActiveSessionModal.PEERS -> {
                PeerPresenceSheet(
                    session = session,
                    sessions = uiState.sessions,
                    peerPresences = uiState.peerPresences,
                    peerOverlaps = sessionOverlaps,
                    peerMessages = timeline?.peerMessages.orEmpty(),
                    onRefresh = {
                        if (session.hostId.isNotBlank() && session.projectId.isNotBlank()) {
                            actions.onRefreshPeers(session.hostId, session.projectId)
                            actions.onRefreshPeerMessages(session.hostId, session.projectId, session.id, 50)
                        }
                    },
                    onJumpToSession = { targetSid -> actions.onOpenThread(targetSid) },
                    onDismiss = { activeModal = ActiveSessionModal.NONE },
                    isGitProject = isGitProject,
                )
            }

            ActiveSessionModal.MEMORIES -> {
                MemoriesSheet(
                    session = session,
                    projectName = projectName,
                    memories = uiState.memoriesByProject[session.projectId].orEmpty(),
                    onRefresh = { scope ->
                        if (session.hostId.isNotBlank() && session.projectId.isNotBlank()) {
                            actions.onRefreshMemories(session.hostId, session.projectId, session.id, scope)
                        }
                    },
                    onUpsertMemory = { scope, key, content, tags ->
                        if (session.hostId.isNotBlank() && session.projectId.isNotBlank()) {
                            actions.onUpsertMemory(
                                session.hostId,
                                session.projectId,
                                if (scope == "session") session.id else "",
                                scope,
                                key,
                                content,
                                tags,
                            )
                        }
                    },
                    onDeleteMemory = { scope, key ->
                        if (session.hostId.isNotBlank() && session.projectId.isNotBlank()) {
                            actions.onDeleteProjectMemory(session.hostId, session.projectId, scope, key)
                        }
                    },
                    onDismiss = { activeModal = ActiveSessionModal.NONE },
                )
            }

            ActiveSessionModal.NONE -> Unit
        }
    }

    inspectedFileLink?.let { inspected ->
        val startLine = inspected.lineStart ?: 0
        val endLine = inspected.lineEnd ?: 0
        val alreadyAttached = composerAttachments.any {
            it.path == inspected.attachPath && it.startLine == startLine && it.endLine == endLine
        }
        val canPreviewOrDownload = resolvedHostId.isNotBlank() &&
            (resolvedProjectId.isNotBlank() || currentWorktreeId.isNotBlank())
        FileLinkActionSheet(
            file = inspected,
            canAttachToComposer = session != null,
            alreadyAttached = alreadyAttached,
            allowOpenInDiff = isGitProject && ThreadPane.DIFF in visiblePanes,
            onOpenInDiff = { diffPath ->
                selectedDiffFile = diffPath
                if (ThreadPane.DIFF in visiblePanes) {
                    activePane = ThreadPane.DIFF
                }
            },
            onPreviewArtifact = if (canPreviewOrDownload) {
                { targetPath -> previewArtifactPath = targetPath }
            } else {
                null
            },
            onShareArtifact = if (canPreviewOrDownload) {
                { targetPath ->
                    actions.onDownloadWorkspaceFile(
                        resolvedHostId,
                        resolvedProjectId,
                        currentWorktreeId,
                        targetPath,
                    ) { res ->
                        res.onSuccess { (meta, bytes) ->
                            val name = meta.name.ifBlank { targetPath.substringAfterLast('/') }
                            val mime = meta.mimeType.ifBlank { guessMimeTypeForPath(name) }
                            fileSharer.openOrShareFile(name, mime, bytes, shareOnly = true)
                        }
                    }
                }
            } else {
                null
            },
            onAttachToComposer = { file ->
                val targetStart = file.lineStart ?: 0
                val targetEnd = file.lineEnd ?: 0
                if (composerAttachments.none {
                        it.path == file.attachPath && it.startLine == targetStart && it.endLine == targetEnd
                    }
                ) {
                    composerAttachments.add(
                        ContextAttachment(
                            kind = "file",
                            path = file.attachPath,
                            startLine = targetStart,
                            endLine = targetEnd,
                        ),
                    )
                    syncComposerDraft(nextAttachments = composerAttachments.toList())
                }
            },
            onDismiss = { inspectedFileLink = null },
        )
    }

    val activePreviewPath = previewArtifactPath
    if (activePreviewPath != null && resolvedHostId.isNotBlank()) {
        WorkspaceArtifactPreviewModal(
            hostId = resolvedHostId,
            projectId = resolvedProjectId,
            worktreeId = currentWorktreeId,
            filePath = activePreviewPath,
            uiState = uiState,
            actions = actions,
            onDismiss = {
                previewArtifactPath = null
                actions.onClearTablePreview()
            },
            onLinkClick = { target ->
                when (target) {
                    is MarkdownLinkTarget.WebUrl -> runCatching { uriHandler.openUri(target.url) }
                    is MarkdownLinkTarget.DeepLink -> actions.onHandleDeepLink(target.url)
                    is MarkdownLinkTarget.FileLink -> {
                        val nextPath = target.file.attachPath.ifBlank { target.file.displayPath }
                        if (isPreviewableArtifactExtension(target.file.fileName)) {
                            previewArtifactPath = nextPath
                        } else {
                            previewArtifactPath = null
                            actions.onClearTablePreview()
                            inspectedFileLink = target.file
                        }
                    }
                    is MarkdownLinkTarget.AnchorLink -> Unit
                }
            },
        )
    }

    val outlineState = activeOutline
    if (outlineState != null) {
        DocumentOutlineModalSheet(
            headings = outlineState.headings,
            onJumpToHeading = { headingIdx, heading ->
                activeOutline = null
                if (activePane != ThreadPane.CHAT) {
                    activePane = ThreadPane.CHAT
                }
                val targetTitleSlug = normalizeAnchorSlug(computeHeadingAnchorSlug(heading.title))
                var sameTitleOccurrence = 0
                if (targetTitleSlug.isNotEmpty()) {
                    for (i in 0 until headingIdx.coerceAtMost(outlineState.headings.size)) {
                        if (normalizeAnchorSlug(computeHeadingAnchorSlug(outlineState.headings[i].title)) == targetTitleSlug) {
                            sameTitleOccurrence++
                        }
                    }
                }
                val targetLazyRowIdx = resolveLazyRowIndexForOutlineHeading(
                    projection = virtualizedTimeline,
                    logicalItemIdx = outlineState.itemIndex,
                    heading = heading,
                    sameTitleOccurrenceIdx = sameTitleOccurrence,
                )
                if (targetLazyRowIdx >= 0) {
                    autoScrollController.disengageAutoFollow()
                    coroutineScope.launch {
                        listState.animateScrollToItem(timelineHeaderItemCount + targetLazyRowIdx)
                    }
                }
            },
            onDismiss = { activeOutline = null },
        )
    }
}

@Composable
private fun ThreadComposerInputDock(
    session: Session,
    sid: String,
    timeline: SessionTimeline?,
    resolvedProjectId: String,
    hostName: String,
    hostPhase: String,
    projectName: String,
    isGitProject: Boolean,
    liveBranch: String,
    targetMergeBranch: String,
    composerWorktreeBusy: Boolean,
    composerWorktreeCreating: Boolean,
    composerWorktreeBusyBranch: String,
    isTurnActive: Boolean,
    effectiveBaseAccess: String,
    isPlanMode: Boolean,
    sessionContextUsage: ContextWindowUsage?,
    composerMentionLookup: MentionLookup,
    effectiveWorktreeFiles: List<String>,
    modifiedFileSet: Set<String>,
    effectiveCommands: List<io.github.xinghe98.skein.protocol.SlashCommand>,
    projectSessions: List<Session>,
    peerPresences: Map<String, PeerPresence>,
    projectWorktrees: List<WorktreeInfo>,
    roles: List<ResolvedModelRole>,
    onEnsureRolesLoaded: () -> Unit = {},
    composerValueState: MutableState<TextFieldValue>,
    composerExternalEditSeqState: MutableLongState,
    composerAttachments: androidx.compose.runtime.snapshots.SnapshotStateList<ContextAttachment>,
    attachmentError: String?,
    dismissedAutocompleteText: String?,
    onDismissedAutocompleteChange: (String?) -> Unit,
    composerExpanded: Boolean,
    onComposerExpandedChange: (Boolean) -> Unit,
    hasActiveSheet: Boolean,
    syncComposerDraft: (String, List<ContextAttachment>) -> Unit,
    scheduleDebouncedDraftTextSync: () -> Unit,
    flushUnsyncedDraftText: () -> Unit,
    cancelPendingDraftSync: () -> Unit,
    onClearAttachmentError: () -> Unit,
    onAppendPickedAttachments: (List<ContextAttachment>) -> Unit,
    onSetAttachmentError: (String) -> Unit,
    onOpenAttachSheet: () -> Unit,
    onSubmitMessage: (String, List<ContextAttachment>) -> Unit,
    onInterruptAndSend: (String, List<ContextAttachment>) -> Unit,
    onQueueTurn: (String, List<ContextAttachment>) -> Unit,
    onStopTurn: () -> Unit,
    onRecordTyping: () -> Unit,
    onOpenAccessSheet: () -> Unit,
    onOpenWhereSheet: () -> Unit,
    onOpenModelSheet: () -> Unit,
) {
    val composerValue = composerValueState.value
    val promptHistoryNav = remember(sid) { PromptHistoryNavigator() }
    var lastHistoryRecalledText by remember(sid) { mutableStateOf<String?>(null) }
    val recentSentPrompts = remember(sid) { mutableStateListOf<String>() }
    val sessionPromptHistory = remember(timeline, recentSentPrompts.toList()) {
        collectSessionPromptHistory(timeline, recentSentPrompts.toList())
    }
    LaunchedEffect(composerValue.text) {
        if (promptHistoryNav.isBrowsing && composerValue.text != lastHistoryRecalledText) {
            promptHistoryNav.reset()
            lastHistoryRecalledText = null
        }
    }
    fun recordSentPrompt(prompt: String) {
        val trimmed = prompt.trim()
        if (trimmed.isEmpty()) return
        if (recentSentPrompts.lastOrNull() == trimmed) return
        recentSentPrompts.add(trimmed)
        if (recentSentPrompts.size > 64) {
            recentSentPrompts.removeAt(0)
        }
    }
    val composerTextFieldState = remember(sid) {
        TextFieldState(
            initialText = composerValueState.value.text,
            initialSelection = composerValueState.value.selection,
        )
    }
    val rawTrigger = remember(composerValue.text, composerValue.selection, composerValue.composition) {
        val cursor = resolveAutocompleteCursor(composerValue)
        detectAutocompleteTrigger(composerValue.text, cursor, composerValue.composition)
    }
    val activeTrigger = if (dismissedAutocompleteText == composerValue.text) {
        rawTrigger.copy(kind = AutocompleteKind.NONE)
    } else {
        rawTrigger
    }
    val currentOnEnsureRolesLoaded by rememberUpdatedState(onEnsureRolesLoaded)
    LaunchedEffect(activeTrigger.kind == AutocompleteKind.FILES, roles.isEmpty()) {
        if (activeTrigger.kind == AutocompleteKind.FILES && roles.isEmpty()) {
            currentOnEnsureRolesLoaded()
        }
    }

    ComposerAutocompleteTray(
        trigger = activeTrigger,
        worktreeFiles = effectiveWorktreeFiles,
        modifiedFiles = modifiedFileSet,
        commands = effectiveCommands,
        onSelectFile = { filePath ->
            val replacement = if (filePath.any { it.isWhitespace() }) {
                "${formatFileMentionToken(filePath)} "
            } else {
                ""
            }
            val nextValue = applyAutocompleteSelectionToTextFieldState(
                textFieldState = composerTextFieldState,
                fallbackValue = composerValueState.value,
                fallbackTrigger = activeTrigger,
                replacement = replacement,
            ) ?: return@ComposerAutocompleteTray
            if (composerAttachments.none {
                it.kind.equals(ProtocolConstants.ATTACHMENT_FILE, ignoreCase = true) &&
                    it.path == filePath
            }) {
                composerAttachments.add(
                    ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = filePath),
                )
            }
            promptHistoryNav.reset()
            composerValueState.value = nextValue
            onDismissedAutocompleteChange(null)
            syncComposerDraft(nextValue.text, composerAttachments.toList())
        },
        onSelectCommand = { cmd ->
            val nextValue = applyAutocompleteSelectionToTextFieldState(
                textFieldState = composerTextFieldState,
                fallbackValue = composerValueState.value,
                fallbackTrigger = activeTrigger,
                replacement = "/${cmd.name} ",
            ) ?: return@ComposerAutocompleteTray
            promptHistoryNav.reset()
            composerValueState.value = nextValue
            onDismissedAutocompleteChange(null)
            syncComposerDraft(nextValue.text, composerAttachments.toList())
        },
        onDismiss = { onDismissedAutocompleteChange(composerValueState.value.text) },
        projectSessions = projectSessions,
        currentSessionId = sid,
        projectId = resolvedProjectId,
        peerPresences = peerPresences,
        worktrees = projectWorktrees,
        onSelectSession = { targetSession ->
            val nextValue = applyAutocompleteSelectionToTextFieldState(
                textFieldState = composerTextFieldState,
                fallbackValue = composerValueState.value,
                fallbackTrigger = activeTrigger,
                replacement = "",
            ) ?: return@ComposerAutocompleteTray
            if (composerAttachments.none {
                it.kind.equals(ProtocolConstants.ATTACHMENT_SESSION, ignoreCase = true) &&
                    it.path == targetSession.id
            }) {
                composerAttachments.add(
                    ContextAttachment(
                        kind = ProtocolConstants.ATTACHMENT_SESSION,
                        path = targetSession.id,
                        content = targetSession.title.trim().ifEmpty { targetSession.id },
                    ),
                )
            }
            promptHistoryNav.reset()
            composerValueState.value = nextValue
            onDismissedAutocompleteChange(null)
            syncComposerDraft(nextValue.text, composerAttachments.toList())
        },
        roles = roles,
        isGitProject = isGitProject,
        onSelectRole = { selectedRole ->
            val canonical = ModelRoleRules.canonicalRoleName(selectedRole.name)
            if (canonical.isNotEmpty()) {
                val nextValue = applyAutocompleteSelectionToTextFieldState(
                    textFieldState = composerTextFieldState,
                    fallbackValue = composerValueState.value,
                    fallbackTrigger = activeTrigger,
                    replacement = "@$canonical ",
                ) ?: return@ComposerAutocompleteTray
                promptHistoryNav.reset()
                composerValueState.value = nextValue
                onDismissedAutocompleteChange(null)
                syncComposerDraft(nextValue.text, composerAttachments.toList())
            }
        },
    )

    ExplicitFourVerbComposer(
        value = composerValue,
        externalTextFieldState = composerTextFieldState,
        externalEditSeq = composerExternalEditSeqState.longValue,
        attachments = composerAttachments,
        attachmentError = attachmentError,
        mentionLookup = composerMentionLookup,
        hostName = hostName,
        hostPhase = hostPhase,
        isRunning = isTurnActive,
        backgroundActive = !isTurnActive &&
            !session.archived &&
            session.status != ProtocolConstants.SESSION_STOPPED &&
            session.status != ProtocolConstants.SESSION_ERROR &&
            session.hasBackgroundActivity(),
        canSteer = session.capabilities.canSteer,
        supportsCancel = session.capabilities.supportsCancel,
        isSubmittingDraft = false,
        isDraftMode = false,
        baseAccessMode = effectiveBaseAccess,
        isPlanMode = isPlanMode,
        isGitProject = isGitProject,
        branchLabel = if (isGitProject) liveBranch.ifBlank { targetMergeBranch } else "",
        isNewWorktreeDraft = false,
        isMovingWorktree = isGitProject && composerWorktreeBusy,
        isCreatingWorktree = isGitProject && composerWorktreeCreating,
        movingBranchLabel = if (isGitProject) composerWorktreeBusyBranch else "",
        harness = session.harness,
        modelLabel = session.model,
        effort = session.reasoningEffort,
        contextUsage = sessionContextUsage,
        composerExpanded = composerExpanded,
        onComposerExpandedChange = onComposerExpandedChange,
        hasActiveSheet = hasActiveSheet,
        onTypingActivity = onRecordTyping,
        onStepPromptHistoryUp = { currentText, selection ->
            if (hasActiveSheet || activeTrigger.kind != AutocompleteKind.NONE) {
                null
            } else {
                val res = promptHistoryNav.stepUp(
                    entries = sessionPromptHistory,
                    currentText = currentText,
                    selStart = selection.start,
                    selEnd = selection.end,
                )
                if (!res.handled) {
                    null
                } else {
                    lastHistoryRecalledText = if (promptHistoryNav.isBrowsing) res.text else null
                    composerValueState.value = TextFieldValue(
                        text = res.text,
                        selection = TextRange(res.text.length),
                    )
                    onDismissedAutocompleteChange(res.text)
                    syncComposerDraft(res.text, composerAttachments.toList())
                    res.text
                }
            }
        },
        onStepPromptHistoryDown = { currentText, selection ->
            if (hasActiveSheet || activeTrigger.kind != AutocompleteKind.NONE) {
                null
            } else {
                val res = promptHistoryNav.stepDown(
                    currentText = currentText,
                    selStart = selection.start,
                    selEnd = selection.end,
                )
                if (!res.handled) {
                    null
                } else {
                    lastHistoryRecalledText = if (promptHistoryNav.isBrowsing) res.text else null
                    composerValueState.value = TextFieldValue(
                        text = res.text,
                        selection = TextRange(res.text.length),
                    )
                    onDismissedAutocompleteChange(res.text)
                    syncComposerDraft(res.text, composerAttachments.toList())
                    res.text
                }
            }
        },
        onPromptHistoryCursorMoved = { promptHistoryNav.markCursorMoved() },
        onInputFocusLost = flushUnsyncedDraftText,
        onValueChange = { next ->
            val textChanged = next.text != composerValueState.value.text
            if (textChanged) {
                promptHistoryNav.reset()
                lastHistoryRecalledText = null
                onDismissedAutocompleteChange(null)
            }
            composerValueState.value = next
            if (textChanged) {
                scheduleDebouncedDraftTextSync()
            }
        },
        onRemoveAttachment = { att ->
            val removedOrdinal = imageAttachmentOrdinal(composerAttachments.toList(), att)
            composerAttachments.remove(att)
            if (removedOrdinal > 0) {
                val updated = removeImageMentionAndRenumber(
                    value = composerValueState.value,
                    removedOrdinal = removedOrdinal,
                )
                if (updated.text != composerValueState.value.text) {
                    promptHistoryNav.reset()
                    lastHistoryRecalledText = null
                    onDismissedAutocompleteChange(null)
                }
                composerValueState.value = updated
                composerExternalEditSeqState.longValue++
                syncComposerDraft(updated.text, composerAttachments.toList())
            } else {
                syncComposerDraft(composerValueState.value.text, composerAttachments.toList())
            }
        },
        onDismissAttachmentError = onClearAttachmentError,
        onPasteAttachments = { picked ->
            promptHistoryNav.reset()
            lastHistoryRecalledText = null
            onAppendPickedAttachments(picked)
        },
        onAttachmentError = onSetAttachmentError,
        onOpenAttachSheet = onOpenAttachSheet,
        onSendOrSteer = {
            val trimmed = composerValueState.value.text.trim()
            if (trimmed.isNotEmpty() || composerAttachments.isNotEmpty()) {
                val atts = mergeComposerMentionAttachments(
                    text = trimmed,
                    existing = composerAttachments.toList(),
                    worktreeFiles = effectiveWorktreeFiles,
                    roles = roles,
                )
                recordSentPrompt(trimmed)
                promptHistoryNav.reset()
                cancelPendingDraftSync()
                onSubmitMessage(trimmed, atts)
                composerValueState.value = TextFieldValue("")
                composerExternalEditSeqState.longValue++
                composerAttachments.clear()
                onClearAttachmentError()
                onComposerExpandedChange(false)
            }
        },
        onInterruptAndSend = {
            val trimmed = composerValueState.value.text.trim()
            if (trimmed.isNotEmpty() || composerAttachments.isNotEmpty()) {
                val atts = mergeComposerMentionAttachments(
                    text = trimmed,
                    existing = composerAttachments.toList(),
                    worktreeFiles = effectiveWorktreeFiles,
                    roles = roles,
                )
                recordSentPrompt(trimmed)
                promptHistoryNav.reset()
                cancelPendingDraftSync()
                onInterruptAndSend(trimmed, atts)
                composerValueState.value = TextFieldValue("")
                composerExternalEditSeqState.longValue++
                composerAttachments.clear()
                onClearAttachmentError()
                onComposerExpandedChange(false)
            }
        },
        onQueueTurn = {
            val trimmed = composerValueState.value.text.trim()
            if (trimmed.isNotEmpty() || composerAttachments.isNotEmpty()) {
                val atts = mergeComposerMentionAttachments(
                    text = trimmed,
                    existing = composerAttachments.toList(),
                    worktreeFiles = effectiveWorktreeFiles,
                    roles = roles,
                )
                recordSentPrompt(trimmed)
                promptHistoryNav.reset()
                cancelPendingDraftSync()
                onQueueTurn(trimmed, atts)
                composerValueState.value = TextFieldValue("")
                composerExternalEditSeqState.longValue++
                composerAttachments.clear()
                onClearAttachmentError()
                onComposerExpandedChange(false)
            }
        },
        onStopTurn = onStopTurn,
        onOpenAccessSheet = onOpenAccessSheet,
        onOpenWhereSheet = onOpenWhereSheet,
        onOpenModelSheet = onOpenModelSheet,
    )
}

private fun isRoleSlugChar(ch: Char): Boolean =
    (ch in 'a'..'z') || (ch in 'A'..'Z') || (ch in '0'..'9') || ch == '_' || ch == '-'

private fun isRoleMentionLeftBoundary(ch: Char): Boolean = isMentionPrefixBoundary(ch)

private fun isRoleMentionRightBoundary(ch: Char): Boolean = isRoleMentionSuffixBoundary(ch)

private fun maskBracketAndQuotedMentions(text: String): CharArray {
    val chars = text.toCharArray()
    var i = 0
    while (i < chars.size - 1) {
        if (chars[i] == '@' && (chars[i + 1] == '[' || chars[i + 1] == '"')) {
            val closeChar = if (chars[i + 1] == '[') ']' else '"'
            var j = i + 2
            var foundClose = -1
            while (j < chars.size) {
                val c = chars[j]
                if (c == '\n' || c == '\r') break
                if (c == closeChar) {
                    foundClose = j
                    break
                }
                j++
            }
            if (foundClose >= 0) {
                for (k in i..foundClose) {
                    chars[k] = ' '
                }
                i = foundClose + 1
                continue
            }
        }
        i++
    }
    return chars
}

private data class ExtractedRoleMentions(
    val attachments: List<ContextAttachment>,
    val textWithoutRoleTokens: String,
)

private fun extractRoleMentionsWithMask(
    text: String,
    roles: List<ResolvedModelRole>,
): ExtractedRoleMentions {
    if (text.isEmpty() || !text.contains('@') || roles.isEmpty()) {
        return ExtractedRoleMentions(emptyList(), text)
    }
    val delegatableByName = LinkedHashMap<String, ResolvedModelRole>()
    ModelRoleRules.delegatableRoles(roles).forEach { role ->
        if (role.name !in delegatableByName) {
            delegatableByName[role.name] = role
        }
    }
    if (delegatableByName.isEmpty()) {
        return ExtractedRoleMentions(emptyList(), text)
    }

    val masked = maskBracketAndQuotedMentions(text)
    val remainingForFiles = text.toCharArray()
    val attachments = ArrayList<ContextAttachment>()
    val seenRoles = HashSet<String>()

    var i = 0
    while (i < masked.size) {
        if (masked[i] != '@') {
            i++
            continue
        }
        val leftOk = i == 0 || isRoleMentionLeftBoundary(masked[i - 1])
        var slugEnd = i + 1
        while (slugEnd < masked.size && isRoleSlugChar(masked[slugEnd])) {
            slugEnd++
        }
        if (!leftOk || slugEnd == i + 1) {
            i = slugEnd.coerceAtLeast(i + 1)
            continue
        }
        val rightOk = slugEnd == masked.size || isRoleMentionRightBoundary(masked[slugEnd])
        if (!rightOk) {
            i = slugEnd
            continue
        }
        val rawSlug = masked.concatToString(startIndex = i + 1, endIndex = slugEnd)
        val canonicalSlug = ModelRoleRules.canonicalRoleName(rawSlug)
        val matchedRole = delegatableByName[canonicalSlug]
        if (matchedRole != null) {
            if (seenRoles.add(matchedRole.name)) {
                attachments += ContextAttachment(
                    kind = ProtocolConstants.CONTEXT_ATTACHMENT_ROLE,
                    path = matchedRole.name,
                    content = ModelRoleRules.formatRoleTargetSummary(matchedRole.effectiveTarget),
                )
            }
            for (k in i until slugEnd) {
                remainingForFiles[k] = ' '
            }
        }
        i = slugEnd
    }

    return ExtractedRoleMentions(
        attachments = attachments,
        textWithoutRoleTokens = remainingForFiles.concatToString(),
    )
}

/**
 * Extracts standalone `@<role>` mentions from composer text matching delegatable host roles
 * (Desktop parity: masks `@[...]` and `@"..."` spans, enforces strict left/right boundaries,
 * resolves legacy `fast` -> `task`, and deduplicates by canonical role slug).
 */
internal fun extractRoleMentionAttachments(
    text: String,
    roles: List<ResolvedModelRole>,
): List<ContextAttachment> = extractRoleMentionsWithMask(text, roles).attachments

internal fun mergeComposerMentionAttachments(
    text: String,
    existing: List<ContextAttachment>,
    worktreeFiles: List<String>,
    roles: List<ResolvedModelRole>,
): List<ContextAttachment> {
    val (roleAttachments, textWithoutRoles) = extractRoleMentionsWithMask(text, roles)
    val lookup = buildComposerMentionLookup(
        roles = roles,
        worktreeFiles = worktreeFiles,
    )
    val resolvedSpans = findMentionSpans(text, lookup)
    val spanFileMentions = resolvedSpans.filter { it.kind == MentionSpanKind.FILE }
    val maskedForFallback = textWithoutRoles.toCharArray()
    for (span in resolvedSpans) {
        val end = span.end.coerceAtMost(maskedForFallback.size)
        for (i in span.start until end) {
            maskedForFallback[i] = ' '
        }
    }
    val fallbackMentions = extractFileMentions(maskedForFallback.concatToString())
    if (roleAttachments.isEmpty() && spanFileMentions.isEmpty() && fallbackMentions.isEmpty()) return existing

    val out = existing.toMutableList()
    for (roleAtt in roleAttachments) {
        val canonical = ModelRoleRules.canonicalRoleName(roleAtt.path)
        val alreadyPresent = out.any {
            it.kind.equals(ProtocolConstants.CONTEXT_ATTACHMENT_ROLE, ignoreCase = true) &&
                ModelRoleRules.canonicalRoleName(it.path) == canonical
        }
        if (!alreadyPresent) {
            out += roleAtt
        }
    }

    for (fileSpan in spanFileMentions) {
        val matched = fileSpan.target
        if (out.none { it.kind.equals(ProtocolConstants.ATTACHMENT_FILE, ignoreCase = true) && it.path == matched }) {
            out += ContextAttachment(
                kind = ProtocolConstants.ATTACHMENT_FILE,
                path = matched,
                startLine = fileSpan.startLine,
            )
        }
    }

    if (fallbackMentions.isNotEmpty() && worktreeFiles.isNotEmpty()) {
        val workspaceDirs = extractWorkspaceDirectories(worktreeFiles)
        val knownFiles = worktreeFiles.toSet()
        val knownDirs = workspaceDirs.toSet()
        for (mention in fallbackMentions) {
            val matched = when {
                mention in knownFiles -> mention
                mention in knownDirs -> mention
                "$mention/" in knownDirs -> "$mention/"
                else -> worktreeFiles.firstOrNull {
                    it.endsWith("/$mention", ignoreCase = true) || it.equals(mention, ignoreCase = true)
                } ?: workspaceDirs.firstOrNull {
                    it.endsWith("/$mention", ignoreCase = true) ||
                        it.equals(mention, ignoreCase = true) ||
                        it.endsWith("/$mention/", ignoreCase = true) ||
                        it.equals("$mention/", ignoreCase = true)
                }
            } ?: continue
            if (out.none { it.kind.equals(ProtocolConstants.ATTACHMENT_FILE, ignoreCase = true) && it.path == matched }) {
                out += ContextAttachment(kind = ProtocolConstants.ATTACHMENT_FILE, path = matched)
            }
        }
    }
    return out
}

// -----------------------------------------------------------------------------
// Header, Search Strip & 4-Segment Bar
// -----------------------------------------------------------------------------

internal data class ParentLineageInfo(
    val parentSessionId: String,
    val displayTitle: String,
    val canJump: Boolean,
)

internal fun resolveParentLineage(
    session: Session?,
    sessions: List<Session>,
): ParentLineageInfo? {
    val parentId = session?.parentSessionId?.trim().orEmpty()
    if (parentId.isEmpty()) return null
    val parentSession = sessions.firstOrNull { it.id == parentId }
    val displayTitle = parentSession?.title?.trim().orEmpty()
        .ifEmpty {
            if (parentId.length > 12) "${parentId.take(12)}…" else parentId
        }
    return ParentLineageInfo(
        parentSessionId = parentId,
        displayTitle = displayTitle,
        canJump = parentSession != null,
    )
}

@Composable
private fun ThreadDualLayerHeader(
    session: Session?,
    parentLineage: ParentLineageInfo? = null,
    projectName: String,
    hostName: String,
    hostPhase: String,
    backgroundActive: Boolean = false,
    liveBranch: String,
    sourceSnapshotBranch: String,
    overlapCount: Int,
    totalAdditions: Int,
    totalDeletions: Int,
    hasCommitConflicts: Boolean,
    headerColor: Color,
    showBottomHairline: Boolean,
    searchOpen: Boolean,
    showBackButton: Boolean,
    showCommitButton: Boolean,
    isGitProject: Boolean = true,
    wideReadingMode: Boolean = false,
    renamingActive: Boolean,
    renameDraft: String,
    overflowExpanded: Boolean,
    disableHeaderContent: Boolean = false,
    onBack: () -> Unit,
    onOpenParentThread: (String) -> Unit = {},
    onStartRename: () -> Unit,
    onRenameDraftChange: (String) -> Unit,
    onCommitRename: () -> Unit,
    onCancelRename: () -> Unit,
    onOpenCommitSheet: () -> Unit,
    onToggleSearch: () -> Unit,
    onToggleOverflow: (Boolean) -> Unit,
    onOpenHandoff: () -> Unit,
    onOpenPeers: () -> Unit,
    onOpenMemories: () -> Unit,
    onOpenPty: () -> Unit,
    onTogglePin: () -> Unit = {},
    onToggleArchive: () -> Unit,
    onToggleWideReading: () -> Unit = {},
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val scheme = MaterialTheme.colorScheme
    val controlInk = if (colors.isDark) colors.accent else tokens.primaryBtnBg

    val baseSubtitleText = remember(projectName, hostName) {
        when {
            projectName.isNotBlank() && hostName.isNotBlank() -> "$projectName @ $hostName"
            projectName.isNotBlank() -> projectName
            hostName.isNotBlank() -> hostName
            else -> ""
        }
    }
    val bgSuffix = if (backgroundActive) skeinString(SkeinStr.collab_phase_background) else ""
    val subtitleText = remember(baseSubtitleText, bgSuffix) {
        when {
            bgSuffix.isEmpty() -> baseSubtitleText
            baseSubtitleText.isEmpty() -> bgSuffix
            else -> "$baseSubtitleText · $bgSuffix"
        }
    }
    val hasBranchDrift = isGitProject &&
        sourceSnapshotBranch.isNotBlank() &&
        liveBranch.isNotBlank() &&
        sourceSnapshotBranch != liveBranch
    val hostTint = when (hostPhase) {
        ProtocolConstants.PHASE_LIVE -> tokens.statusDone
        ProtocolConstants.PHASE_SYNCING_SEQ -> tokens.statusApproval
        ProtocolConstants.PHASE_DISCONNECTED -> colors.textMuted
        else -> null
    }

    // Scroll-reactive session header
    Surface(
        color = headerColor,
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .padding(horizontal = 8.dp, vertical = 3.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (showBackButton) {
                    SkeinBackButton(
                        onClick = onBack,
                        contentDescription = skeinString(SkeinStr.nav_back),
                        size = 30.dp,
                        iconSize = 18.dp,
                    )
                }

                Row(
                    modifier = Modifier
                        .weight(1f)
                        .skeinDisabledGrayscale(disabled = disableHeaderContent),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                if (session != null && renamingActive) {
                    Surface(
                        modifier = Modifier.weight(1f),
                        shape = RoundedCornerShape(10.dp),
                        color = SkeinTheme.cardBg,
                        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                    ) {
                        BasicTextField(
                            value = renameDraft,
                            onValueChange = onRenameDraftChange,
                            singleLine = true,
                            textStyle = MaterialTheme.typography.titleMedium.copy(color = colors.text),
                            cursorBrush = SolidColor(controlInk),
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 10.dp, vertical = 5.dp),
                        )
                    }
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Check,
                        contentDescription = skeinString(SkeinStr.thread_rename_save),
                        onClick = onCommitRename,
                        size = 28.dp,
                        iconSize = 15.dp,
                        containerColor = lerp(scheme.surfaceContainerHighest, tokens.statusDone, 0.2f),
                        contentColor = tokens.statusDone,
                    )
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Close,
                        contentDescription = skeinString(SkeinStr.common_cancel),
                        onClick = onCancelRename,
                        size = 28.dp,
                        iconSize = 15.dp,
                        containerColor = Color.Transparent,
                        contentColor = colors.textMuted,
                    )
                } else {
                    val titleText = session?.title?.ifBlank { session.id }
                        ?: skeinString(SkeinStr.draft_thread_title)
                    Column(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(14.dp))
                            .then(
                                if (session != null) {
                                    Modifier.clickable(role = Role.Button, onClick = onStartRename)
                                } else {
                                    Modifier
                                },
                            )
                            .padding(horizontal = 6.dp, vertical = 2.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Text(
                            text = titleText,
                            color = colors.text,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                            textAlign = TextAlign.Center,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (subtitleText.isNotEmpty()) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(5.dp),
                            ) {
                                if (hostTint != null) {
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .clip(CircleShape)
                                            .background(hostTint),
                                    )
                                }
                                Text(
                                    text = subtitleText,
                                    color = colors.textMuted,
                                    style = MaterialTheme.typography.bodySmall,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                    }

                    if (showCommitButton) {
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(CircleShape)
                                .clickable(role = Role.Button, onClick = onOpenCommitSheet),
                            contentAlignment = Alignment.Center,
                        ) {
                            Surface(
                                shape = CircleShape,
                                color = if (hasCommitConflicts) {
                                    lerp(SkeinTheme.cardBg, tokens.statusFailed, 0.16f)
                                } else {
                                    tokens.primaryBtnBg
                                },
                                contentColor = if (hasCommitConflicts) {
                                    tokens.statusFailed
                                } else {
                                    tokens.primaryBtnText
                                },
                                border = if (hasCommitConflicts) {
                                    BorderStroke(0.5.dp, tokens.statusFailed.copy(alpha = 0.55f))
                                } else {
                                    null
                                },
                            ) {
                                Row(
                                    modifier = Modifier
                                        .defaultMinSize(minHeight = 26.dp)
                                        .padding(horizontal = 8.dp, vertical = 3.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                                ) {
                                    Text(
                                        text = skeinString(SkeinStr.thread_action_commit),
                                        color = if (hasCommitConflicts) tokens.statusFailed else tokens.primaryBtnText,
                                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.sp),
                                        fontWeight = FontWeight.SemiBold,
                                        maxLines = 1,
                                        softWrap = false,
                                    )
                                    if (totalAdditions > 0 || totalDeletions > 0) {
                                        if (hasCommitConflicts) {
                                            DiffStatsText(additions = totalAdditions, deletions = totalDeletions)
                                        } else {
                                            Text(
                                                text = "+$totalAdditions -$totalDeletions",
                                                color = tokens.primaryBtnText.copy(alpha = 0.82f),
                                                style = SkeinTypographyTokens.monoSmall.copy(fontSize = 10.5.sp),
                                                maxLines = 1,
                                                softWrap = false,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }

                    if (session != null) {
                        SkeinTonalCircleButton(
                            icon = Icons.Outlined.Search,
                            contentDescription = skeinString(SkeinStr.thread_action_search),
                            onClick = onToggleSearch,
                            size = 28.dp,
                            iconSize = 15.dp,
                            containerColor = if (searchOpen) {
                                tokens.secondaryBtnBg
                            } else {
                                Color.Transparent
                            },
                            contentColor = if (searchOpen) controlInk else colors.text,
                        )

                        Box {
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.MoreVert,
                                contentDescription = skeinString(SkeinStr.thread_action_more),
                                onClick = { onToggleOverflow(true) },
                                size = 28.dp,
                                iconSize = 15.dp,
                                containerColor = Color.Transparent,
                                contentColor = colors.text,
                            )
                            DropdownMenu(
                                expanded = overflowExpanded,
                                onDismissRequest = { onToggleOverflow(false) },
                                shape = RoundedCornerShape(14.dp),
                                containerColor = SkeinTheme.sheetBg,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                if (!session.archived) {
                                    DropdownMenuItem(
                                        text = {
                                            Text(
                                                text = skeinString(
                                                    if (session.pinned) {
                                                        SkeinStr.thread_action_unpin
                                                    } else {
                                                        SkeinStr.thread_action_pin
                                                    },
                                                ),
                                                color = colors.text,
                                            )
                                        },
                                        leadingIcon = {
                                            Icon(
                                                imageVector = if (session.pinned) {
                                                    Icons.Filled.PushPin
                                                } else {
                                                    Icons.Outlined.PushPin
                                                },
                                                contentDescription = null,
                                                tint = if (session.pinned) colors.activeControlTint else colors.textMuted,
                                            )
                                        },
                                        onClick = onTogglePin,
                                    )
                                }
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = skeinString(SkeinStr.thread_action_rename),
                                            color = colors.text,
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(Icons.Outlined.Edit, contentDescription = null, tint = colors.textMuted)
                                    },
                                    onClick = {
                                        onToggleOverflow(false)
                                        onStartRename()
                                    },
                                )
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = skeinString(SkeinStr.thread_action_handoff),
                                            color = colors.text,
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(Icons.Outlined.SwapHoriz, contentDescription = null, tint = colors.textMuted)
                                    },
                                    onClick = onOpenHandoff,
                                )
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = skeinString(SkeinStr.settings_peer_section),
                                            color = colors.text,
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(Icons.Outlined.Groups, contentDescription = null, tint = colors.textMuted)
                                    },
                                    onClick = onOpenPeers,
                                )
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = skeinString(SkeinStr.thread_action_memories),
                                            color = colors.text,
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(Icons.Outlined.Memory, contentDescription = null, tint = colors.textMuted)
                                    },
                                    onClick = onOpenMemories,
                                )
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = skeinString(SkeinStr.thread_action_terminal),
                                            color = colors.text,
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(Icons.Outlined.Terminal, contentDescription = null, tint = colors.textMuted)
                                    },
                                    onClick = onOpenPty,
                                )
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = skeinString(
                                                if (wideReadingMode) {
                                                    SkeinStr.workspace_wide_reading_off
                                                } else {
                                                    SkeinStr.workspace_wide_reading_on
                                                },
                                            ),
                                            color = colors.text,
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(Icons.Outlined.TableChart, contentDescription = null, tint = colors.textMuted)
                                    },
                                    onClick = onToggleWideReading,
                                )
                                HorizontalDivider(thickness = 0.5.dp, color = tokens.hairlineBorder)
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = skeinString(
                                                if (session.archived) {
                                                    SkeinStr.thread_action_reactivate
                                                } else {
                                                    SkeinStr.thread_action_archive
                                                },
                                            ),
                                            color = colors.text,
                                        )
                                    },
                                    leadingIcon = {
                                        Icon(
                                            imageVector = if (session.archived) {
                                                Icons.Outlined.Unarchive
                                            } else {
                                                Icons.Outlined.Archive
                                            },
                                            contentDescription = null,
                                            tint = colors.textMuted,
                                        )
                                    },
                                    onClick = onToggleArchive,
                                )
                            }
                        }
                    }
                }
                }
            }

            // Conditional metadata/alert pills when parent lineage, branch drift, or peer overlap is active
            if (parentLineage != null || hasBranchDrift || overlapCount > 0) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .padding(start = 16.dp, end = 16.dp, bottom = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                ) {
                    if (parentLineage != null) {
                        val badgeLabel = skeinString(SkeinStr.thread_parent_badge, parentLineage.displayTitle)
                        val jumpCd = skeinString(SkeinStr.thread_parent_jump_cd)
                        val lineageEnabled = parentLineage.canJump && !disableHeaderContent
                        val pillFill = if (parentLineage.canJump) {
                            lerp(colors.surfaceInset, tokens.statusPlan, SKEIN_PILL_TINT_ALPHA)
                        } else {
                            colors.surfaceInset
                        }
                        val pillContentColor = if (parentLineage.canJump) {
                            tokens.statusPlan
                        } else {
                            colors.textMuted
                        }
                        SkeinCompactSurface(
                            onClick = {
                                if (lineageEnabled) {
                                    onOpenParentThread(parentLineage.parentSessionId)
                                }
                            },
                            enabled = lineageEnabled,
                            shape = CircleShape,
                            color = pillFill,
                            contentColor = pillContentColor,
                            border = BorderStroke(
                                0.5.dp,
                                if (parentLineage.canJump) {
                                    tokens.statusPlan.copy(alpha = 0.35f)
                                } else {
                                    tokens.hairlineBorder
                                },
                            ),
                            modifier = Modifier.semantics {
                                if (parentLineage.canJump) {
                                    contentDescription = "$jumpCd: ${parentLineage.displayTitle}"
                                }
                            },
                        ) {
                            Row(
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 26.dp)
                                    .padding(horizontal = 9.dp, vertical = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                Text(
                                    text = "↳",
                                    color = pillContentColor,
                                    style = SkeinTypographyTokens.monoSmall,
                                    fontWeight = FontWeight.SemiBold,
                                    maxLines = 1,
                                    softWrap = false,
                                )
                                Text(
                                    text = badgeLabel,
                                    color = pillContentColor,
                                    style = MaterialTheme.typography.labelMedium,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.widthIn(max = 220.dp),
                                )
                                if (parentLineage.canJump) {
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Outlined.CallMade,
                                        contentDescription = null,
                                        tint = pillContentColor,
                                        modifier = Modifier.size(12.dp),
                                    )
                                }
                            }
                        }
                    }
                    if (hasBranchDrift) {
                        SkeinPill(
                            label = "⎇ $sourceSnapshotBranch → $liveBranch",
                            accentColor = tokens.statusApproval,
                            monospace = true,
                        )
                    }
                    if (overlapCount > 0) {
                        SkeinPill(
                            label = skeinString(SkeinStr.sidebar_overlap_badge, overlapCount),
                            accentColor = tokens.statusApproval,
                            modifier = Modifier
                                .clip(CircleShape)
                                .clickable(role = Role.Button, onClick = onOpenPeers),
                        )
                    }
                }
            }
            if (showBottomHairline) {
                HorizontalDivider(
                    thickness = 0.5.dp,
                    color = tokens.hairlineBorder,
                )
            }
        }
    }
}

@Composable
private fun ThreadSearchStrip(
    query: String,
    matchCount: Int,
    activeMatchIndex: Int,
    containerColor: Color,
    onQueryChanged: (String) -> Unit,
    onPrevMatch: () -> Unit,
    onNextMatch: () -> Unit,
    onClose: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val controlInk = if (colors.isDark) colors.accent else tokens.primaryBtnBg
    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = containerColor,
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Surface(
                modifier = Modifier.weight(1f),
                shape = RoundedCornerShape(11.dp),
                color = SkeinTheme.chipBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 38.dp)
                        .padding(horizontal = 12.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Search,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier.size(17.dp),
                    )
                    Box(
                        modifier = Modifier.weight(1f),
                        contentAlignment = Alignment.CenterStart,
                    ) {
                        if (query.isEmpty()) {
                            Text(
                                text = skeinString(SkeinStr.thread_search_placeholder),
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodyMedium,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        BasicTextField(
                            value = query,
                            onValueChange = onQueryChanged,
                            singleLine = true,
                            textStyle = MaterialTheme.typography.bodyMedium.copy(color = colors.text),
                            cursorBrush = SolidColor(controlInk),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    if (query.isNotBlank()) {
                        if (matchCount > 0) {
                            SkeinPill(
                                label = skeinString(
                                    SkeinStr.thread_search_matches,
                                    (activeMatchIndex + 1).coerceIn(1, matchCount),
                                    matchCount,
                                ),
                                accentColor = if (colors.isDark) colors.accent else colors.text,
                                monospace = true,
                            )
                        } else {
                            Text(
                                text = skeinString(SkeinStr.thread_search_no_match),
                                color = tokens.statusFailed,
                                style = SkeinTypographyTokens.monoSmall,
                            )
                        }
                    }
                }
            }
            SkeinTonalCircleButton(
                icon = Icons.Outlined.KeyboardArrowUp,
                contentDescription = skeinString(SkeinStr.thread_search_prev),
                onClick = onPrevMatch,
                enabled = matchCount > 0,
                size = 28.dp,
                iconSize = 15.dp,
                minTouchTarget = 36.dp,
                containerColor = tokens.secondaryBtnBg,
            )
            SkeinTonalCircleButton(
                icon = Icons.Outlined.KeyboardArrowDown,
                contentDescription = skeinString(SkeinStr.thread_search_next),
                onClick = onNextMatch,
                enabled = matchCount > 0,
                size = 28.dp,
                iconSize = 15.dp,
                minTouchTarget = 36.dp,
                containerColor = tokens.secondaryBtnBg,
            )
            SkeinTonalCircleButton(
                icon = Icons.Outlined.Close,
                contentDescription = skeinString(SkeinStr.common_close),
                onClick = onClose,
                size = 28.dp,
                iconSize = 15.dp,
                minTouchTarget = 36.dp,
                containerColor = Color.Transparent,
                contentColor = colors.textMuted,
            )
        }
    }
}

// -----------------------------------------------------------------------------
// Editorial Transcript Item Views
// -----------------------------------------------------------------------------

private const val USER_BUBBLE_COLLAPSE_CHAR_THRESHOLD: Int = 6_000
private const val USER_BUBBLE_COLLAPSE_LINE_THRESHOLD: Int = 140
private const val USER_BUBBLE_PREVIEW_MAX_CHARS: Int = 4_500
private const val USER_BUBBLE_PREVIEW_MAX_LINES: Int = 100
private const val USER_BUBBLE_TEXT_CHUNK_MAX_CHARS: Int = 4_000
private const val USER_BUBBLE_MAX_EXPANDED_CHARS: Int = 64_000
private const val USER_BUBBLE_MAX_EXPANDED_VISUAL_LINES: Int = 2_200
private const val USER_BUBBLE_ESTIMATED_WRAP_COLS: Int = 38

private const val THOUGHT_SURFACE_MAX_EXPANDED_CHARS: Int = 48_000
private const val THOUGHT_SURFACE_MAX_EXPANDED_VISUAL_LINES: Int = 1_800
private const val THOUGHT_ESTIMATED_WRAP_COLS: Int = 44

@Immutable
internal data class UserBubbleTextLayoutBounds(
    val totalLines: Int,
    val isCollapsible: Boolean,
    val previewEndOffset: Int,
    val expandedSafeEndOffset: Int,
    val isHardTruncatedWhenExpanded: Boolean,
)

private fun safeSurrogateCutIndex(text: String, rawCut: Int): Int {
    val clamped = rawCut.coerceIn(0, text.length)
    if (clamped in 1 until text.length &&
        text[clamped - 1].isHighSurrogate() &&
        text[clamped].isLowSurrogate()
    ) {
        return clamped - 1
    }
    return clamped
}

private fun safeLineOrSurrogateCutIndex(text: String, rawCut: Int, lookback: Int = 256): Int {
    val clamped = safeSurrogateCutIndex(text, rawCut)
    if (clamped >= text.length || clamped <= 0) return clamped
    val floor = (clamped - lookback).coerceAtLeast(1)
    for (idx in (clamped - 1) downTo floor) {
        if (text[idx] == '\n') {
            return idx
        }
    }
    return clamped
}

internal fun inspectUserBubbleTextLayout(text: String): UserBubbleTextLayoutBounds {
    val len = text.length
    if (len == 0) {
        return UserBubbleTextLayoutBounds(
            totalLines = 0,
            isCollapsible = false,
            previewEndOffset = 0,
            expandedSafeEndOffset = 0,
            isHardTruncatedWhenExpanded = false,
        )
    }
    var physicalLines = 1
    var estimatedVisualLines = 1
    var currentLineCols = 0
    var previewEnd = -1
    var expandedEnd = -1

    for (i in 0 until len) {
        val ch = text[i]
        if (ch == '\n') {
            if (previewEnd < 0 && physicalLines >= USER_BUBBLE_PREVIEW_MAX_LINES) {
                previewEnd = i
            }
            physicalLines++
            estimatedVisualLines++
            currentLineCols = 0
        } else {
            currentLineCols++
            if (currentLineCols > 0 && currentLineCols % USER_BUBBLE_ESTIMATED_WRAP_COLS == 0) {
                estimatedVisualLines++
            }
            if (previewEnd < 0 && i + 1 >= USER_BUBBLE_PREVIEW_MAX_CHARS && i + 1 < len) {
                previewEnd = safeLineOrSurrogateCutIndex(text, i + 1, lookback = 120)
            }
        }
        if (expandedEnd < 0 &&
            i + 1 < len &&
            (i + 1 >= USER_BUBBLE_MAX_EXPANDED_CHARS || estimatedVisualLines >= USER_BUBBLE_MAX_EXPANDED_VISUAL_LINES)
        ) {
            expandedEnd = safeLineOrSurrogateCutIndex(text, i + 1)
        }
    }

    val resolvedPreviewEnd = if (previewEnd >= 0) previewEnd else len
    val resolvedExpandedEnd = if (expandedEnd >= 0) expandedEnd else len
    val collapsible = len > USER_BUBBLE_COLLAPSE_CHAR_THRESHOLD ||
        physicalLines > USER_BUBBLE_COLLAPSE_LINE_THRESHOLD
    val reportedTotalLines = if (physicalLines <= 1 && len > USER_BUBBLE_COLLAPSE_CHAR_THRESHOLD) {
        estimatedVisualLines
    } else {
        physicalLines
    }
    return UserBubbleTextLayoutBounds(
        totalLines = reportedTotalLines,
        isCollapsible = collapsible,
        previewEndOffset = resolvedPreviewEnd,
        expandedSafeEndOffset = resolvedExpandedEnd,
        isHardTruncatedWhenExpanded = resolvedExpandedEnd < len,
    )
}

internal fun splitAnnotatedStringIntoChunks(
    styled: AnnotatedString,
    maxChunkChars: Int = USER_BUBBLE_TEXT_CHUNK_MAX_CHARS,
): List<AnnotatedString> {
    val safeMax = maxChunkChars.coerceAtLeast(256)
    if (styled.length <= safeMax) return listOf(styled)
    val raw = styled.text
    val out = ArrayList<AnnotatedString>((raw.length / safeMax) + 2)
    var cursor = 0
    val minLookbackFloorOffset = safeMax / 2
    while (cursor < raw.length) {
        val remaining = raw.length - cursor
        if (remaining <= safeMax) {
            out.add(styled.subSequence(cursor, raw.length))
            break
        }
        val hardLimit = safeSurrogateCutIndex(raw, cursor + safeMax)
        val searchFloor = (cursor + minLookbackFloorOffset).coerceAtMost(hardLimit)
        var newlineCut = -1
        for (idx in (hardLimit - 1) downTo searchFloor) {
            if (raw[idx] == '\n') {
                newlineCut = idx
                break
            }
        }
        if (newlineCut >= cursor) {
            out.add(styled.subSequence(cursor, newlineCut))
            cursor = newlineCut + 1
            if (cursor == raw.length) {
                // Preserve a trailing blank line when the original string ended with '\n'
                out.add(AnnotatedString(""))
                break
            }
        } else {
            val safeCut = if (hardLimit > cursor) hardLimit else (cursor + 1).coerceAtMost(raw.length)
            out.add(styled.subSequence(cursor, safeCut))
            cursor = safeCut
        }
    }
    return out
}

private fun boundExpandedThoughtMarkdown(markdown: String): Pair<String, Boolean> {
    val len = markdown.length
    if (len == 0) return "" to false
    var visualLines = 1
    var lineCols = 0
    for (i in 0 until len) {
        val ch = markdown[i]
        if (ch == '\n') {
            visualLines++
            lineCols = 0
        } else {
            lineCols++
            if (lineCols > 0 && lineCols % THOUGHT_ESTIMATED_WRAP_COLS == 0) {
                visualLines++
            }
        }
        if (i + 1 < len &&
            (i + 1 >= THOUGHT_SURFACE_MAX_EXPANDED_CHARS || visualLines >= THOUGHT_SURFACE_MAX_EXPANDED_VISUAL_LINES)
        ) {
            val cut = safeLineOrSurrogateCutIndex(markdown, i + 1)
            return (markdown.substring(0, cut).trimEnd('\r') + "\n\n…") to true
        }
    }
    return markdown to false
}

@Composable
private fun UserChatBubbleSurface(
    text: String,
    steered: Boolean,
    attachments: List<ContextAttachment>,
    annotations: List<InlineAnnotation>,
    searchQuery: String = "",
    hostId: String = "",
    projectId: String = "",
    worktreeId: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    onOpenSession: ((String) -> Unit)? = null,
    onInspectFileAttachment: ((ContextAttachment) -> Unit)? = null,
    onInspectAnnotation: ((InlineAnnotation) -> Unit)? = null,
    border: BorderStroke? = null,
    onClick: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val bodyStyle = SkeinTheme.chatStyle(SkeinChatTypography.body)
    // Desktop parity (timeline.go user bubble): SurfaceHover in dark, SidebarBg (= surface_inset) in light.
    val bubbleBg = if (colors.isDark) {
        colors.surfaceHover
    } else {
        colors.surfaceInset
    }
    val highlightBg = lerp(bubbleBg, colors.accent, 0.24f)
    val bubbleShape = RoundedCornerShape(18.dp)
    val effectiveBorder = border ?: BorderStroke(0.5.dp, tokens.hairlineBorder.copy(alpha = if (colors.isDark) 0.5f else 0.7f))
    val (imageAttachments, nonImageAttachments) = remember(attachments) {
        partitionUserBubbleAttachments(attachments)
    }

    // Right-aligned crisp iOS chat bubble
    Surface(
        modifier = modifier.then(
            if (onClick != null) {
                Modifier
                    .clip(bubbleShape)
                    .clickable(role = Role.Button, onClick = onClick)
            } else {
                Modifier
            },
        ),
        shape = bubbleShape,
        color = bubbleBg,
        border = effectiveBorder,
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 15.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            if (steered || nonImageAttachments.isNotEmpty() || annotations.isNotEmpty()) {
                FlowRow(
                    horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                    verticalArrangement = Arrangement.spacedBy(Space1),
                ) {
                    if (steered) {
                        SkeinPill(
                            label = skeinString(SkeinStr.timeline_steered_badge),
                            accentColor = colors.statusSteer,
                        )
                    }
                    nonImageAttachments.forEach { att ->
                        when {
                            att.kind.equals(ProtocolConstants.ATTACHMENT_SESSION, ignoreCase = true) -> {
                                val label = att.content.trim().ifEmpty { att.path }
                                val targetSid = att.path.trim()
                                MentionAttachmentPill(
                                    label = "◈ @$label",
                                    glyph = null,
                                    accentColor = tokens.statusWorking,
                                    bubbleBg = bubbleBg,
                                    monospace = false,
                                    onClick = if (onOpenSession != null && targetSid.isNotEmpty()) {
                                        { onOpenSession(targetSid) }
                                    } else {
                                        null
                                    },
                                )
                            }
                            att.kind.equals(ProtocolConstants.CONTEXT_ATTACHMENT_ROLE, ignoreCase = true) -> {
                                val roleSlug = ModelRoleRules.canonicalRoleName(att.path)
                                    .ifEmpty { att.path.trim() }
                                if (roleSlug.isNotEmpty()) {
                                    MentionAttachmentPill(
                                        label = "@$roleSlug",
                                        glyph = "✦",
                                        accentColor = colors.accent,
                                        bubbleBg = bubbleBg,
                                        monospace = false,
                                    )
                                }
                            }
                            else -> {
                                val base = mentionPathDisplayBase(att.path).ifBlank { att.path }
                                val label = if (att.startLine > 0) "@$base:L${att.startLine}" else "@$base"
                                MentionAttachmentPill(
                                    label = label,
                                    glyph = "◫",
                                    accentColor = tokens.colleague2,
                                    bubbleBg = bubbleBg,
                                    monospace = true,
                                    onClick = if (onInspectFileAttachment != null && att.path.isNotBlank()) {
                                        { onInspectFileAttachment(att) }
                                    } else {
                                        null
                                    },
                                )
                            }
                        }
                    }
                    annotations.forEach { ann ->
                        val base = ann.filePath.substringAfterLast('/').ifBlank { ann.filePath }
                        MentionAttachmentPill(
                            label = "@$base:L${ann.line}",
                            glyph = "◫",
                            accentColor = tokens.statusPlan,
                            bubbleBg = bubbleBg,
                            monospace = true,
                            onClick = if (onInspectAnnotation != null && ann.filePath.isNotBlank()) {
                                { onInspectAnnotation(ann) }
                            } else {
                                null
                            },
                        )
                    }
                }
            }

            if (imageAttachments.isNotEmpty()) {
                UserBubbleImageAttachmentStrip(
                    imageAttachments = imageAttachments,
                    hostId = hostId,
                    projectId = projectId,
                    worktreeId = worktreeId,
                    linkContext = linkContext,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                )
            }

            if (text.isNotBlank() || (imageAttachments.isEmpty() && nonImageAttachments.isEmpty() && annotations.isEmpty())) {
                val textHash = remember(text) { fastStringHash(text) }
                var textExpanded by rememberSaveable(text.length, textHash) { mutableStateOf(false) }
                val layoutBounds = remember(text) { inspectUserBubbleTextLayout(text) }
                val isCollapsedPreview = layoutBounds.isCollapsible && !textExpanded
                val displayRawText = remember(text, layoutBounds, isCollapsedPreview) {
                    when {
                        isCollapsedPreview -> {
                            val cut = layoutBounds.previewEndOffset.coerceIn(0, text.length)
                            if (cut < text.length) {
                                text.substring(0, cut).trimEnd('\r') + "\n…"
                            } else {
                                text
                            }
                        }
                        layoutBounds.isHardTruncatedWhenExpanded -> {
                            val cut = layoutBounds.expandedSafeEndOffset.coerceIn(0, text.length)
                            text.substring(0, cut).trimEnd('\r') + "\n…"
                        }
                        else -> text
                    }
                }
                val styledText = remember(
                    displayRawText,
                    attachments,
                    annotations,
                    searchQuery,
                    tokens.statusWorking,
                    colors.accent,
                    tokens.colleague2,
                    tokens.colleague4,
                    bubbleBg,
                    highlightBg,
                    colors.text,
                ) {
                    buildUserBubbleAnnotatedText(
                        text = displayRawText,
                        attachments = attachments,
                        annotations = annotations,
                        searchQuery = searchQuery,
                        sessionColor = tokens.statusWorking,
                        roleColor = colors.accent,
                        fileColor = tokens.colleague2,
                        imageColor = tokens.colleague4,
                        bubbleBg = bubbleBg,
                        searchHighlightBg = highlightBg,
                        searchHighlightFg = colors.text,
                    )
                }
                val styledChunks = remember(styledText) {
                    splitAnnotatedStringIntoChunks(styledText, USER_BUBBLE_TEXT_CHUNK_MAX_CHARS)
                }
                if (onClick != null) {
                    Column(verticalArrangement = Arrangement.spacedBy(0.dp)) {
                        styledChunks.forEach { chunk ->
                            Text(
                                text = chunk,
                                color = colors.text,
                                style = bodyStyle,
                            )
                        }
                    }
                } else {
                    SelectionContainer {
                        Column(verticalArrangement = Arrangement.spacedBy(0.dp)) {
                            styledChunks.forEach { chunk ->
                                Text(
                                    text = chunk,
                                    color = colors.text,
                                    style = bodyStyle,
                                )
                            }
                        }
                    }
                }
                if (layoutBounds.isCollapsible) {
                    val clipboard = rememberPlatformClipboard()
                    var copiedFullPrompt by remember(text.length, textHash) { mutableStateOf(false) }
                    LaunchedEffect(copiedFullPrompt) {
                        if (copiedFullPrompt) {
                            delay(1500L)
                            copiedFullPrompt = false
                        }
                    }
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        if (!textExpanded) {
                            SkeinContextChip(
                                label = skeinString(SkeinStr.markdown_content_expand_full, layoutBounds.totalLines),
                                leadingGlyph = null,
                                leadingIcon = Icons.Outlined.ExpandMore,
                                tint = colors.text,
                                containerColor = SkeinTheme.cardBg,
                                onClick = { textExpanded = true },
                            )
                        } else {
                            SkeinContextChip(
                                label = skeinString(SkeinStr.common_collapse),
                                leadingGlyph = null,
                                leadingIcon = Icons.Outlined.KeyboardArrowUp,
                                tint = colors.textMuted,
                                containerColor = SkeinTheme.cardBg,
                                onClick = { textExpanded = false },
                            )
                            if (layoutBounds.isHardTruncatedWhenExpanded) {
                                SkeinContextChip(
                                    label = skeinString(
                                        if (copiedFullPrompt) SkeinStr.common_copied else SkeinStr.common_copy,
                                    ),
                                    leadingGlyph = null,
                                    leadingIcon = if (copiedFullPrompt) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                    tint = if (copiedFullPrompt) tokens.statusDone else colors.textMuted,
                                    containerColor = SkeinTheme.cardBg,
                                    onClick = {
                                        clipboard.copyText("prompt", text)
                                        copiedFullPrompt = true
                                    },
                                )
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun UserChatBubbleCard(
    text: String,
    steered: Boolean,
    attachments: List<ContextAttachment>,
    annotations: List<InlineAnnotation>,
    searchQuery: String = "",
    hostId: String = "",
    projectId: String = "",
    worktreeId: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    onOpenSession: ((String) -> Unit)? = null,
    onInspectFileAttachment: ((ContextAttachment) -> Unit)? = null,
    onInspectAnnotation: ((InlineAnnotation) -> Unit)? = null,
    isPending: Boolean = false,
    deliveryFailed: Boolean = false,
    onRetry: (() -> Unit)? = null,
    onDismiss: (() -> Unit)? = null,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val showPendingIndicator = isPending && !deliveryFailed
    // Pending row reserves 12.dp start + 24.dp ellipsis + 8.dp gap = 44.dp so the bubble's
    // max width, wrapping, and right edge stay pixel-identical once delivery completes.
    val rowStartPadding = if (showPendingIndicator) 12.dp else 44.dp
    val bubbleBorder = if (deliveryFailed) {
        BorderStroke(1.dp, tokens.statusFailed.copy(alpha = 0.65f))
    } else {
        null
    }

    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = Alignment.End,
        verticalArrangement = Arrangement.spacedBy(SpaceTight),
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = rowStartPadding),
            horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            if (showPendingIndicator) {
                GentleEllipsisIndicator(
                    color = colors.textMuted,
                    contentDescription = skeinString(SkeinStr.timeline_optimistic_pending),
                    modifier = Modifier.size(width = 24.dp, height = 14.dp),
                )
            }
            UserChatBubbleSurface(
                text = text,
                steered = steered,
                attachments = attachments,
                annotations = annotations,
                searchQuery = searchQuery,
                hostId = hostId,
                projectId = projectId,
                worktreeId = worktreeId,
                linkContext = linkContext,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                onOpenSession = onOpenSession,
                onInspectFileAttachment = onInspectFileAttachment,
                onInspectAnnotation = onInspectAnnotation,
                border = bubbleBorder,
                onClick = null,
                modifier = Modifier.weight(1f, fill = false),
            )
        }

        if (deliveryFailed && onRetry != null && onDismiss != null) {
            FlowRow(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 44.dp),
                horizontalArrangement = Arrangement.spacedBy(Space2, Alignment.End),
                verticalArrangement = Arrangement.spacedBy(Space1),
                itemVerticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = skeinString(SkeinStr.timeline_optimistic_failed),
                    color = tokens.statusFailed,
                    style = SkeinTheme.chatStyle(SkeinChatTypography.activitySubtitle),
                    fontWeight = FontWeight.Medium,
                    textAlign = TextAlign.End,
                )
                SkeinCompactSurface(
                    onClick = onRetry,
                    shape = CircleShape,
                    color = lerp(SkeinTheme.chipBg, tokens.statusFailed, 0.16f),
                    contentColor = tokens.statusFailed,
                    pressedScale = 0.95f,
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 28.dp)
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.common_retry),
                            style = MaterialTheme.typography.labelMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
                SkeinCompactSurface(
                    onClick = onDismiss,
                    shape = CircleShape,
                    color = SkeinTheme.chipBg,
                    contentColor = colors.text,
                    pressedScale = 0.95f,
                ) {
                    Box(
                        modifier = Modifier
                            .defaultMinSize(minHeight = 28.dp)
                            .padding(horizontal = 10.dp, vertical = 4.dp),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.timeline_optimistic_dismiss),
                            style = MaterialTheme.typography.labelMedium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun UserTurnBubbleCard(
    message: TimelineMessage,
    searchQuery: String,
    hostId: String = "",
    projectId: String = "",
    worktreeId: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    onOpenSession: ((String) -> Unit)? = null,
    onInspectFileAttachment: ((ContextAttachment) -> Unit)? = null,
    onInspectAnnotation: ((InlineAnnotation) -> Unit)? = null,
) {
    UserChatBubbleCard(
        text = message.content,
        steered = message.steered,
        attachments = message.attachments,
        annotations = message.annotations,
        searchQuery = searchQuery,
        hostId = hostId,
        projectId = projectId,
        worktreeId = worktreeId,
        linkContext = linkContext,
        onLoadWorkspaceImage = onLoadWorkspaceImage,
        onOpenSession = onOpenSession,
        onInspectFileAttachment = onInspectFileAttachment,
        onInspectAnnotation = onInspectAnnotation,
        isPending = false,
        deliveryFailed = false,
    )
}

@Composable
private fun AssistantThinkingStatusPill(
    blockKey: String,
    isThinkingActive: Boolean,
    hasThoughts: Boolean,
    hasExpandableThought: Boolean,
    thinkingStartedAtMs: Long,
    totalThoughtMs: Long,
    thoughtExpanded: Boolean,
    reducedMotion: Boolean,
    onToggleThought: () -> Unit,
) {
    if (!isThinkingActive && !hasThoughts) return

    val colors = SkeinTheme.colors
    val localeTag = LocalSkeinLocale.current
    val animationsActive = LocalSkeinAnimationsActive.current
    val fallbackStartMs = remember(blockKey) { currentEpochMillis() }
    val effectiveThinkingStartMs = remember(blockKey, thinkingStartedAtMs, fallbackStartMs) {
        val now = currentEpochMillis()
        when {
            thinkingStartedAtMs <= 0L -> fallbackStartMs
            // Guard against positive host clock skew so live elapsed never stalls at 0s
            thinkingStartedAtMs > now + 5_000L -> fallbackStartMs
            else -> thinkingStartedAtMs
        }
    }
    var liveElapsedMs by remember(blockKey, effectiveThinkingStartMs) {
        mutableStateOf((currentEpochMillis() - effectiveThinkingStartMs).coerceAtLeast(0L))
    }
    LaunchedEffect(isThinkingActive, effectiveThinkingStartMs, reducedMotion, animationsActive) {
        if (!isThinkingActive || !animationsActive) return@LaunchedEffect
        while (true) {
            val elapsed = (currentEpochMillis() - effectiveThinkingStartMs).coerceAtLeast(0L)
            liveElapsedMs = elapsed
            val tickMs = when {
                reducedMotion -> 1000L
                elapsed < 10_000L -> 200L
                else -> 1000L
            }
            delay(tickMs)
        }
    }

    val thoughtLabel = resolveThoughtStatusLabel(
        isThinkingActive = isThinkingActive,
        liveElapsedMs = liveElapsedMs,
        totalThoughtMs = totalThoughtMs,
        localeTag = localeTag,
    )
    if (thoughtLabel.isEmpty()) return

    val tabularMeta = SkeinTheme.chatStyle(SkeinChatTypography.meta).copy(fontFeatureSettings = "tnum")
    val thoughtChevronDeg = SkeinMotion.rememberChevronRotation(
        expanded = thoughtExpanded,
        label = "thought-chevron",
    )

    if (hasExpandableThought) {
        Box(
            modifier = Modifier
                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                .clip(CircleShape)
                .clickable(role = Role.Button, onClick = onToggleThought),
            contentAlignment = Alignment.CenterStart,
        ) {
            Surface(
                shape = CircleShape,
                color = SkeinTheme.chipBg,
                contentColor = colors.textMuted,
            ) {
                Row(
                    modifier = Modifier.padding(start = 9.dp, end = 6.dp, top = 4.dp, bottom = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(3.dp),
                ) {
                    Text(
                        text = thoughtLabel,
                        color = colors.textMuted,
                        style = tabularMeta,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Icon(
                        imageVector = Icons.Outlined.ExpandMore,
                        contentDescription = null,
                        tint = colors.textMuted,
                        modifier = Modifier
                            .size(15.dp)
                            .rotate(thoughtChevronDeg),
                    )
                }
            }
        }
    } else {
        Surface(
            shape = CircleShape,
            color = SkeinTheme.chipBg,
            contentColor = colors.textMuted,
        ) {
            Text(
                text = thoughtLabel,
                color = colors.textMuted,
                style = tabularMeta,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.padding(horizontal = 9.dp, vertical = 4.dp),
            )
        }
    }
}

@Composable
private fun AssistantTurnCard(
    block: TimelineDisplayItem.AssistantTurnBlock,
    thoughtExpanded: Boolean,
    toolsExpanded: Boolean,
    expandedActivityItemIds: Map<String, Boolean>,
    searchQuery: String,
    modifier: Modifier = Modifier,
    bgWaitingIds: Set<String> = emptySet(),
    activeBgTools: Map<String, io.github.xinghe98.skein.protocol.BackgroundActivity> = emptyMap(),
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    peerPresences: Map<String, PeerPresence> = emptyMap(),
    sessions: List<Session> = emptyList(),
    coupledAbove: Boolean = false,
    coupledAboveKind: String = "",
    onToggleThought: () -> Unit,
    onToggleTools: () -> Unit,
    onToggleActivityItem: (String) -> Unit,
    onInspectActivityItem: (String) -> Unit,
    onOpenDiff: () -> Unit,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    stripMarkdownToPlainText: ((String) -> String)? = null,
    extractMarkdownOutline: ((String) -> List<OutlineHeadingDto>)? = null,
    onOpenOutline: ((List<OutlineHeadingDto>) -> Unit)? = null,
    onOpenChildSession: ((String) -> Unit)? = null,
    metricsExpanded: Boolean? = null,
    onMetricsExpandedChange: ((Boolean) -> Unit)? = null,
    slice: MarkdownVirtualSlice? = null,
    segmentedDocument: MarkdownSegmentedDocument? = null,
    isLastSlice: Boolean = true,
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val reducedMotion = rememberReducedMotion()
    val clipboard = rememberPlatformClipboard()
    var copiedMsg by remember(block.key) { mutableStateOf(false) }

    LaunchedEffect(copiedMsg) {
        if (copiedMsg) {
            delay(1500L)
            copiedMsg = false
        }
    }

    val anyThoughtStreaming = block.thoughts.any { !it.completed }
    val isAwaitingFirstContent = block.isStreaming &&
        (block.message == null || block.message.content.isBlank()) &&
        !block.activitySummary.hasActivity &&
        block.toolCalls.isEmpty()
    val isThinkingActive = anyThoughtStreaming || isAwaitingFirstContent
    val headerVisual = resolveAssistantHeaderVisual(block)
    val hasExpandableThought = block.thoughts.any { it.content.isNotBlank() }
    val totalThoughtMs = block.thoughts.sumOf { it.durationMs.coerceAtLeast(0L) }
    val peerFallback = skeinString(SkeinStr.peer_sender_fallback)
    val peerTriggerLabel = block.peerTrigger
        ?.takeIf { !it.overlapNotice }
        ?.let { trigger ->
            val tag = formatPeerTriggerTag(
                trigger = trigger,
                fallbackLabel = peerFallback,
                presences = peerPresences,
                sessions = sessions,
                isGitProject = isGitProject,
            )
            "↩ " + skeinString(SkeinStr.peer_turn_responding_to, tag)
        }

    val landingBeadColor = if (coupledAbove) {
        val effectiveKind = coupledAboveKind.ifBlank { block.peerTrigger?.kind.orEmpty() }
        peerRelayStitchColor(peerKindTint(effectiveKind, colors, tokens), colors)
    } else {
        null
    }

    // Open editorial flow directly on colors.background (zero outer bordered box)
    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        // 1. Crisp compact per-turn harness monogram eyebrow + thinking toggle + optional peer provenance
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 28.dp)
                .then(
                    if (landingBeadColor != null) {
                        Modifier.drawBehind { drawPeerLandingBead(landingBeadColor) }
                    } else {
                        Modifier
                    },
                ),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            FlowRow(
                modifier = Modifier.weight(1f),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
                itemVerticalAlignment = Alignment.CenterVertically,
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Box(
                        modifier = Modifier
                            .size(22.dp)
                            .clip(RoundedCornerShape(7.dp))
                            .background(SkeinTheme.chipBg),
                        contentAlignment = Alignment.Center,
                    ) {
                        val headerReducedMotion = rememberReducedMotion()
                        AnimatedContent(
                            targetState = headerVisual,
                            contentKey = { visual ->
                                when (visual) {
                                    is AssistantHeaderVisual.ActiveActivity ->
                                        "active:${visual.category}:${visual.kind}"
                                    AssistantHeaderVisual.BraidedThinking -> "thinking"
                                    AssistantHeaderVisual.Brand -> "brand:${block.harness}"
                                }
                            },
                            transitionSpec = {
                                if (headerReducedMotion) {
                                    fadeIn(snap()) togetherWith fadeOut(snap())
                                } else {
                                    fadeIn(SkeinMotion.microEffectsSpec(false)) togetherWith
                                        fadeOut(SkeinMotion.exitFastEffectsSpec(false))
                                }
                            },
                            label = "assistant-header-visual",
                        ) { visual ->
                            when (visual) {
                                is AssistantHeaderVisual.ActiveActivity -> {
                                    ActivityCategoryLoader(
                                        category = visual.category,
                                        kind = visual.kind,
                                        name = visual.name,
                                        color = tokens.statusWorking,
                                        modifier = Modifier.size(15.dp),
                                    )
                                }
                                AssistantHeaderVisual.BraidedThinking -> {
                                    BraidedThinkingIndicator(
                                        color = if (colors.isDark) colors.accent else colors.text,
                                        modifier = Modifier.size(width = 16.dp, height = 12.dp),
                                    )
                                }
                                AssistantHeaderVisual.Brand -> {
                                    BrandLogo(
                                        brand = resolveHarnessBrand(block.harness),
                                        size = 14.dp,
                                    )
                                }
                            }
                        }
                    }

                    Text(
                        text = harnessShortName(block.harness),
                        color = colors.textMuted,
                        style = SkeinTheme.chatStyle(SkeinChatTypography.author),
                        maxLines = 1,
                        softWrap = false,
                    )
                }

                AssistantThinkingStatusPill(
                    blockKey = block.key,
                    isThinkingActive = isThinkingActive,
                    hasThoughts = block.thoughts.isNotEmpty(),
                    hasExpandableThought = hasExpandableThought,
                    thinkingStartedAtMs = block.thinkingStartedAtMs,
                    totalThoughtMs = totalThoughtMs,
                    thoughtExpanded = thoughtExpanded,
                    reducedMotion = reducedMotion,
                    onToggleThought = onToggleThought,
                )

                if (peerTriggerLabel != null) {
                    SkeinPill(
                        label = peerTriggerLabel,
                        accentColor = tokens.statusPlan,
                    )
                }

                if (!block.isStreaming && block.stopReason.isNotEmpty()) {
                    val (stopLabelKey, stopTint) = when (block.stopReason) {
                        "cancelled" -> SkeinStr.timeline_stop_reason_cancelled to colors.textMuted
                        "max_tokens" -> SkeinStr.timeline_stop_reason_max_tokens to tokens.statusApproval
                        "error" -> SkeinStr.timeline_stop_reason_error to tokens.statusFailed
                        else -> "" to colors.textMuted
                    }
                    if (stopLabelKey.isNotEmpty()) {
                        SkeinPill(
                            label = skeinString(stopLabelKey),
                            accentColor = stopTint,
                        )
                    }
                }
            }

            if (block.isStreaming && !isAwaitingFirstContent) {
                Surface(
                    shape = CircleShape,
                    color = tokens.statusWorking.copy(alpha = 0.14f),
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 7.dp, vertical = 2.dp),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        BraidedThinkingIndicator(
                            color = tokens.statusWorking,
                            mutedColor = tokens.statusWorking.copy(alpha = 0.45f),
                            modifier = Modifier.size(width = 14.dp, height = 10.dp),
                        )
                        Text(
                            text = skeinString(SkeinStr.timeline_streaming_badge),
                            color = tokens.statusWorking,
                            style = MaterialTheme.typography.labelSmall,
                            fontWeight = FontWeight.Medium,
                            maxLines = 1,
                            softWrap = false,
                        )
                    }
                }
            } else if (!block.isStreaming && block.message != null && block.message.content.isNotBlank()) {
                IconButton(
                    onClick = {
                        val content = block.message.content
                        clipboard.copyText("message", content)
                        copiedMsg = true
                    },
                    modifier = Modifier.size(44.dp),
                ) {
                    Icon(
                        imageVector = if (copiedMsg) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                        contentDescription = skeinString(
                            if (copiedMsg) SkeinStr.common_copied else SkeinStr.common_copy,
                        ),
                        tint = if (copiedMsg) tokens.statusDone else colors.textMuted,
                        modifier = Modifier.size(16.dp),
                    )
                }
            }
        }

        // Expanded verbatim thoughts with subtle 2.dp vertical rail (rendered as compact muted Markdown)
        AnimatedVisibility(
            visible = thoughtExpanded && block.thoughts.any { it.content.isNotBlank() },
            enter = SkeinMotion.expandEnter(reducedMotion),
            exit = SkeinMotion.collapseExit(reducedMotion),
        ) {
            val thoughtRailColor = colors.text.copy(alpha = if (colors.isDark) 0.14f else 0.16f)
            val thoughtMarkdown = remember(block.thoughts) {
                block.thoughts.mapNotNull { it.content.takeIf { c -> c.isNotBlank() } }
                    .joinToString("\n\n")
            }
            val (boundedThoughtMarkdown, isThoughtSurfaceBounded) = remember(thoughtMarkdown) {
                boundExpandedThoughtMarkdown(thoughtMarkdown)
            }
            var copiedFullThought by remember(block.key) { mutableStateOf(false) }
            LaunchedEffect(copiedFullThought) {
                if (copiedFullThought) {
                    delay(1500L)
                    copiedFullThought = false
                }
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 4.dp)
                    .drawBehind {
                        val barW = 2.dp.toPx()
                        drawRoundRect(
                            color = thoughtRailColor,
                            topLeft = Offset(0f, 0f),
                            size = Size(barW, size.height),
                            cornerRadius = CornerRadius(barW / 2f, barW / 2f),
                        )
                    }
                    .padding(start = 12.dp),
            ) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(12.dp),
                    color = SkeinTheme.cardBg,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Column(modifier = Modifier.fillMaxWidth()) {
                        MarkdownText(
                            markdown = boundedThoughtMarkdown,
                            linkContext = linkContext,
                            onLinkClick = onLinkClick,
                            compactMuted = true,
                            onLoadWorkspaceImage = onLoadWorkspaceImage,
                            imageCacheScopeKey = imageCacheScopeKey,
                            formatTableTSV = formatTableTSV,
                            isStreaming = anyThoughtStreaming,
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                        )
                        if (isThoughtSurfaceBounded) {
                            Box(modifier = Modifier.padding(horizontal = 12.dp)) {
                                SkeinContextChip(
                                    label = skeinString(
                                        if (copiedFullThought) SkeinStr.common_copied else SkeinStr.common_copy,
                                    ),
                                    leadingGlyph = null,
                                    leadingIcon = if (copiedFullThought) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                    tint = if (copiedFullThought) tokens.statusDone else colors.textMuted,
                                    onClick = {
                                        clipboard.copyText("thought", thoughtMarkdown)
                                        copiedFullThought = true
                                    },
                                )
                            }
                        }
                        SkeinExpandedCollapseFooter(onCollapse = onToggleThought)
                    }
                }
            }
        }

        // 2. Collapsible Activity Summary Card
        if (block.activitySummary.hasActivity) {
            ActivitySummaryCard(
                summary = block.activitySummary,
                expanded = toolsExpanded,
                expandedItemIds = expandedActivityItemIds,
                onToggleExpanded = onToggleTools,
                onToggleItem = onToggleActivityItem,
                onInspectActiveItem = onInspectActivityItem,
                turnActive = block.isStreaming,
                bgWaitingIds = bgWaitingIds,
                activeBgTools = activeBgTools,
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                onOpenChildSession = onOpenChildSession,
                isGitProject = isGitProject,
            )
        }

        // 3. Open Editorial Assistant Markdown Body (+ search match snippet if active)
        val content = block.message?.content.orEmpty()
        if (content.isNotBlank()) {
            val snippet = if (searchQuery.isNotBlank()) extractSearchSnippet(content, searchQuery) else null
            if (snippet != null) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(12.dp),
                    color = SkeinTheme.cardBg,
                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                ) {
                    Text(
                        text = buildSearchHighlightedText(
                            text = snippet,
                            query = searchQuery,
                            highlightBg = lerp(SkeinTheme.cardBg, colors.accent, 0.22f),
                            highlightFg = colors.text,
                        ),
                        color = colors.textMuted,
                        style = SkeinTheme.chatStyle(SkeinChatTypography.activitySubtitle),
                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                    )
                }
            }
            if (slice != null) {
                MarkdownSliceContent(
                    slice = slice,
                    modifier = Modifier.fillMaxWidth(),
                    linkContext = linkContext,
                    onLinkClick = onLinkClick,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    imageCacheScopeKey = imageCacheScopeKey,
                    formatTableTSV = formatTableTSV,
                    galleryRefs = if (isLastSlice) segmentedDocument?.galleryRefs.orEmpty() else emptyList(),
                    isStreaming = isLastSlice && block.isStreaming,
                )
            } else {
                MarkdownText(
                    markdown = content,
                    linkContext = linkContext,
                    onLinkClick = onLinkClick,
                    onLoadWorkspaceImage = onLoadWorkspaceImage,
                    imageCacheScopeKey = imageCacheScopeKey,
                    formatTableTSV = formatTableTSV,
                    isStreaming = block.isStreaming,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }

        if (isLastSlice) {
            AssistantTurnFooterSection(
                block = block,
                content = content,
                copiedMsg = copiedMsg,
                onCopiedMsg = { copiedMsg = true },
                onOpenDiff = onOpenDiff,
                stripMarkdownToPlainText = stripMarkdownToPlainText,
                extractMarkdownOutline = extractMarkdownOutline,
                onOpenOutline = onOpenOutline,
                metricsExpanded = metricsExpanded,
                onMetricsExpandedChange = onMetricsExpandedChange,
                isGitProject = isGitProject,
            )
        }
    }
}

@Composable
private fun AssistantTurnTailSlice(
    block: TimelineDisplayItem.AssistantTurnBlock,
    slice: MarkdownVirtualSlice,
    segmentedDocument: MarkdownSegmentedDocument?,
    modifier: Modifier = Modifier,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onOpenDiff: () -> Unit,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
    formatTableTSV: ((MarkdownTableDto) -> String)? = null,
    stripMarkdownToPlainText: ((String) -> String)? = null,
    extractMarkdownOutline: ((String) -> List<OutlineHeadingDto>)? = null,
    onOpenOutline: ((List<OutlineHeadingDto>) -> Unit)? = null,
    metricsExpanded: Boolean? = null,
    onMetricsExpandedChange: ((Boolean) -> Unit)? = null,
    isGitProject: Boolean = true,
) {
    var copiedMsg by remember(block.key) { mutableStateOf(false) }
    LaunchedEffect(copiedMsg) {
        if (copiedMsg) {
            delay(1500L)
            copiedMsg = false
        }
    }
    val content = block.message?.content.orEmpty()
    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        MarkdownSliceContent(
            slice = slice,
            modifier = Modifier.fillMaxWidth(),
            linkContext = linkContext,
            onLinkClick = onLinkClick,
            onLoadWorkspaceImage = onLoadWorkspaceImage,
            imageCacheScopeKey = imageCacheScopeKey,
            formatTableTSV = formatTableTSV,
            galleryRefs = segmentedDocument?.galleryRefs.orEmpty(),
            isStreaming = block.isStreaming,
        )
        AssistantTurnFooterSection(
            block = block,
            content = content,
            copiedMsg = copiedMsg,
            onCopiedMsg = { copiedMsg = true },
            onOpenDiff = onOpenDiff,
            stripMarkdownToPlainText = stripMarkdownToPlainText,
            extractMarkdownOutline = extractMarkdownOutline,
            onOpenOutline = onOpenOutline,
            metricsExpanded = metricsExpanded,
            onMetricsExpandedChange = onMetricsExpandedChange,
            isGitProject = isGitProject,
        )
    }
}

@Composable
private fun AssistantTurnFooterSection(
    block: TimelineDisplayItem.AssistantTurnBlock,
    content: String,
    copiedMsg: Boolean,
    onCopiedMsg: () -> Unit,
    onOpenDiff: () -> Unit,
    stripMarkdownToPlainText: ((String) -> String)? = null,
    extractMarkdownOutline: ((String) -> List<OutlineHeadingDto>)? = null,
    onOpenOutline: ((List<OutlineHeadingDto>) -> Unit)? = null,
    metricsExpanded: Boolean? = null,
    onMetricsExpandedChange: ((Boolean) -> Unit)? = null,
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val clipboard = rememberPlatformClipboard()
    val fileSharer = rememberPlatformFileSharer()
    var copiedPlain by remember(block.key) { mutableStateOf(false) }

    LaunchedEffect(copiedPlain) {
        if (copiedPlain) {
            delay(1500L)
            copiedPlain = false
        }
    }

    // 3a. OMP-style Per-Turn Token Throughput & Total Token Footer
    // Reserved at 44.dp while streaming so first-token metrics mount with 0.dp vertical jump,
    // and placed ABOVE post-completion export actions so turn completion never shoves the rate strip down.
    val turnMetrics = block.turnMetrics
    if (turnMetrics != null && turnMetrics.hasDisplayData) {
        TurnMetricsFooter(
            metrics = turnMetrics,
            expanded = metricsExpanded,
            onExpandedChange = onMetricsExpandedChange,
            modifier = Modifier.fillMaxWidth(),
        )
    } else if (block.isStreaming) {
        Spacer(
            modifier = Modifier
                .fillMaxWidth()
                .height(44.dp),
        )
    }

    // 3b. Office document export & outline action bar on completed assistant turns
    if (content.isNotBlank() && !block.isStreaming) {
        val allowOutlineCache = content.length <= MARKDOWN_OUTLINE_CACHE_MAX_CHARS
        val cachedOutline = remember(content, extractMarkdownOutline, allowOutlineCache) {
            if (extractMarkdownOutline == null || !content.contains('#')) {
                emptyList()
            } else if (allowOutlineCache) {
                markdownOutlineCache.get(content)
            } else {
                null
            }
        }
        val outlineHeadings by produceState(
            initialValue = cachedOutline.orEmpty(),
            key1 = content,
            key2 = extractMarkdownOutline,
        ) {
            if (cachedOutline != null) {
                value = cachedOutline
                return@produceState
            }
            val extractor = extractMarkdownOutline ?: return@produceState
            val computed = withContext(Dispatchers.Default) {
                runCatching { extractor(content) }.getOrDefault(emptyList())
            }
            if (allowOutlineCache) {
                markdownOutlineCache.put(content, computed)
            }
            value = computed
        }
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            SkeinContextChip(
                label = skeinString(
                    if (copiedMsg) SkeinStr.common_copied else SkeinStr.turn_action_copy_markdown,
                ),
                leadingGlyph = null,
                leadingIcon = if (copiedMsg) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                tint = if (copiedMsg) tokens.statusDone else colors.textMuted,
                onClick = {
                    clipboard.copyText("markdown", content)
                    onCopiedMsg()
                },
            )
            if (stripMarkdownToPlainText != null) {
                SkeinContextChip(
                    label = skeinString(
                        if (copiedPlain) SkeinStr.turn_action_copied_plain else SkeinStr.turn_action_copy_plain,
                    ),
                    leadingGlyph = null,
                    leadingIcon = if (copiedPlain) Icons.Outlined.Check else Icons.Outlined.Description,
                    tint = if (copiedPlain) tokens.statusDone else colors.textMuted,
                    onClick = {
                        val plain = stripMarkdownToPlainText(content)
                        clipboard.copyText("plain", plain)
                        copiedPlain = true
                    },
                )
            }
            SkeinContextChip(
                label = skeinString(SkeinStr.turn_action_share_md),
                leadingGlyph = null,
                leadingIcon = Icons.Outlined.Share,
                tint = colors.textMuted,
                onClick = {
                    fileSharer.openOrShareFile(
                        fileName = "response.md",
                        mimeType = "text/markdown",
                        bytes = content.encodeToByteArray(),
                        shareOnly = true,
                    )
                },
            )
            if (outlineHeadings.size >= 2 && onOpenOutline != null) {
                SkeinContextChip(
                    label = "${skeinString(SkeinStr.turn_action_outline)} (${outlineHeadings.size})",
                    leadingGlyph = null,
                    leadingIcon = Icons.AutoMirrored.Outlined.FormatListBulleted,
                    tint = colors.activeControlTint,
                    onClick = { onOpenOutline(outlineHeadings) },
                )
            }
        }
    }

    // 4. Tail Diff Summary Pill (Desktop parity: semantic green/red colors, omit zero side, comma-grouped, hide 0 files)
    val hasDiffStats = block.diffFilesCount > 0 || block.diffAdditions > 0 || block.diffDeletions > 0
    if (isGitProject && block.showDiffSummary && hasDiffStats) {
        val filesPrefix = if (block.diffFilesCount > 0) {
            skeinString(SkeinStr.thread_files_changed_chip, block.diffFilesCount, 0, 0)
                .substringBefore("+0")
                .trim()
        } else {
            ""
        }
        val diffSummaryAnnotated = remember(
            filesPrefix,
            block.diffAdditions,
            block.diffDeletions,
            colors.text,
            colors.badgeAddition,
            colors.badgeDeletion,
        ) {
            buildAnnotatedString {
                var wrote = false
                if (filesPrefix.isNotEmpty()) {
                    withStyle(SpanStyle(color = colors.text)) {
                        append(filesPrefix)
                    }
                    wrote = true
                }
                if (block.diffAdditions > 0) {
                    if (wrote) append(' ')
                    withStyle(SpanStyle(color = colors.badgeAddition, fontWeight = FontWeight.SemiBold)) {
                        append('+')
                        append(formatGroupedInt(block.diffAdditions))
                    }
                    wrote = true
                }
                if (block.diffDeletions > 0) {
                    if (wrote) append(' ')
                    withStyle(SpanStyle(color = colors.badgeDeletion, fontWeight = FontWeight.SemiBold)) {
                        append('-')
                        append(formatGroupedInt(block.diffDeletions))
                    }
                }
            }
        }
        SkeinCompactSurface(
            onClick = onOpenDiff,
            shape = RoundedCornerShape(12.dp),
            color = SkeinTheme.cardBg,
            border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            pressedScale = 0.985f,
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .defaultMinSize(minHeight = 44.dp) // design-lint:allow-card-height
                    .padding(horizontal = 13.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = diffSummaryAnnotated,
                    style = SkeinChatTypography.metaMono.copy(fontFeatureSettings = "tnum"),
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = skeinString(SkeinStr.thread_tab_diff) + " ›",
                    color = if (colors.isDark) colors.accent else colors.text,
                    style = MaterialTheme.typography.labelLarge,
                    fontWeight = FontWeight.SemiBold,
                )
            }
        }
    }
}

@Composable
private fun SystemTurnCard(
    message: TimelineMessage,
    searchQuery: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLinkClick: (MarkdownLinkTarget) -> Unit = {},
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    imageCacheScopeKey: String = "",
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val snippet = if (searchQuery.isNotBlank()) extractSearchSnippet(message.content, searchQuery) else null
    Surface(
        modifier = Modifier.fillMaxWidth(),
        shape = RoundedCornerShape(14.dp),
        color = SkeinTheme.cardBg,
        border = BorderStroke(0.5.dp, tokens.hairlineBorder),
    ) {
        Column(
            modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            Text(
                text = skeinString(SkeinStr.timeline_role_system),
                color = colors.textMuted,
                style = SkeinChatTypography.metaMono,
                fontWeight = FontWeight.SemiBold,
            )
            if (snippet != null) {
                Surface(
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(10.dp),
                    color = tokens.trayBg,
                ) {
                    Text(
                        text = buildSearchHighlightedText(
                            text = snippet,
                            query = searchQuery,
                            highlightBg = lerp(tokens.trayBg, colors.accent, 0.24f),
                            highlightFg = colors.text,
                        ),
                        color = colors.text,
                        style = SkeinTheme.chatStyle(SkeinChatTypography.activitySubtitle),
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                    )
                }
            }
            MarkdownText(
                markdown = message.content,
                linkContext = linkContext,
                onLinkClick = onLinkClick,
                onLoadWorkspaceImage = onLoadWorkspaceImage,
                imageCacheScopeKey = imageCacheScopeKey,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun DocumentOutlineModalSheet(
    headings: List<OutlineHeadingDto>,
    onJumpToHeading: (Int, OutlineHeadingDto) -> Unit = { _, _ -> },
    onDismiss: () -> Unit,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val clipboard = rememberPlatformClipboard()
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(top = 4.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween,
            ) {
                Text(
                    text = skeinString(SkeinStr.outline_sheet_title),
                    color = colors.text,
                    style = MaterialTheme.typography.titleLarge,
                    fontWeight = FontWeight.SemiBold,
                )
                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 17.dp,
                )
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 160.dp, max = 380.dp),
            ) {
                if (headings.isEmpty()) {
                    Box(
                        modifier = Modifier.fillMaxSize(),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = skeinString(SkeinStr.outline_sheet_empty),
                            color = colors.textMuted,
                            style = MaterialTheme.typography.bodyMedium,
                        )
                    }
                } else {
                    LazyColumn(
                        modifier = Modifier.fillMaxWidth(),
                        verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
                    ) {
                        itemsIndexed(headings, key = { idx, h -> "$idx-${h.line}-${h.slug}" }) { idx, heading ->
                            val indent = ((heading.level - 1).coerceIn(0, 5) * 14).dp
                            SkeinSegmentedRow(
                                shape = skeinSegmentShape(idx, headings.size),
                                showBottomDivider = idx < headings.lastIndex,
                                contentPadding = PaddingValues(
                                    start = 14.dp + indent,
                                    end = 6.dp,
                                    top = 6.dp,
                                    bottom = 6.dp,
                                ),
                                onClick = {
                                    onJumpToHeading(idx, heading)
                                },
                            ) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .defaultMinSize(minHeight = 44.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                ) {
                                    Text(
                                        text = "H${heading.level.coerceIn(1, 6)}",
                                        color = colors.textMuted,
                                        style = SkeinTypographyTokens.monoSmall,
                                    )
                                    Text(
                                        text = heading.title,
                                        color = colors.text,
                                        style = if (heading.level <= 2) {
                                            MaterialTheme.typography.titleSmall
                                        } else {
                                            MaterialTheme.typography.bodyMedium
                                        },
                                        fontWeight = if (heading.level <= 2) FontWeight.SemiBold else FontWeight.Normal,
                                        maxLines = 2,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f),
                                    )
                                    SkeinTonalCircleButton(
                                        icon = Icons.Outlined.ContentCopy,
                                        contentDescription = skeinString(SkeinStr.common_copy),
                                        onClick = {
                                            clipboard.copyText("heading", heading.title)
                                        },
                                        size = 28.dp,
                                        iconSize = 14.dp,
                                        containerColor = Color.Transparent,
                                        contentColor = colors.textMuted,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FileLinkActionSheet(
    file: ParsedFileLink,
    canAttachToComposer: Boolean,
    alreadyAttached: Boolean,
    onOpenInDiff: (String) -> Unit,
    onAttachToComposer: (ParsedFileLink) -> Unit,
    onDismiss: () -> Unit,
    onPreviewArtifact: ((String) -> Unit)? = null,
    onShareArtifact: ((String) -> Unit)? = null,
    allowOpenInDiff: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val clipboard = rememberPlatformClipboard()
    var copied by remember(file) { mutableStateOf(false) }
    var attachedFeedback by remember(file) { mutableStateOf(alreadyAttached) }

    LaunchedEffect(copied) {
        if (copied) {
            delay(1500L)
            copied = false
        }
    }

    val diffFile = if (allowOpenInDiff) file.matchedDiffFile else null
    val lineBadgeLabel = when {
        file.lineStart != null && file.lineEnd != null && file.lineEnd != file.lineStart ->
            skeinString(SkeinStr.markdown_file_link_lines, file.lineStart, file.lineEnd)
        file.lineStart != null ->
            skeinString(SkeinStr.markdown_file_link_line, file.lineStart)
        else -> null
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        shape = RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp),
        containerColor = SkeinTheme.sheetBg,
        contentColor = colors.text,
        scrimColor = tokens.backdropScrim,
        dragHandle = { BottomSheetDefaults.DragHandle(color = colors.borderControl.copy(alpha = 0.7f)) },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .padding(horizontal = 20.dp)
                .padding(top = 4.dp, bottom = 20.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.Top,
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Box(
                    modifier = Modifier
                        .size(38.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(SkeinTheme.chipBg),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = Icons.Outlined.Description,
                        contentDescription = skeinString(SkeinStr.markdown_file_link_title),
                        tint = colors.accent,
                        modifier = Modifier.size(20.dp),
                    )
                }

                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                ) {
                    Text(
                        text = file.fileName.ifBlank { skeinString(SkeinStr.markdown_file_link_title) },
                        color = colors.text,
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    FlowRow(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        if (lineBadgeLabel != null) {
                            SkeinPill(
                                label = lineBadgeLabel,
                                accentColor = colors.accent,
                                monospace = true,
                            )
                        }
                        if (diffFile != null) {
                            SkeinPill(
                                label = skeinString(SkeinStr.markdown_file_link_in_diff_badge),
                                accentColor = colors.badgeWarning,
                            )
                            if (diffFile.additions > 0 || diffFile.deletions > 0) {
                                Surface(
                                    shape = CircleShape,
                                    color = colors.surfaceInset,
                                    border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                                ) {
                                    DiffStatsText(
                                        additions = diffFile.additions,
                                        deletions = diffFile.deletions,
                                        modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp),
                                    )
                                }
                            }
                        } else if (file.matchedWorktreePath != null || file.relativePath.isNotBlank()) {
                            SkeinPill(
                                label = skeinString(SkeinStr.markdown_file_link_workspace_badge),
                                accentColor = colors.statusInfo,
                            )
                        }
                    }
                }

                SkeinTonalCircleButton(
                    icon = Icons.Outlined.Close,
                    contentDescription = skeinString(SkeinStr.common_close),
                    onClick = onDismiss,
                    size = 32.dp,
                    iconSize = 17.dp,
                )
            }

            Surface(
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(12.dp),
                color = colors.surfaceInset,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                SelectionContainer {
                    Text(
                        text = file.copyTarget,
                        color = colors.text,
                        style = SkeinTypographyTokens.monoMedium,
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                    )
                }
            }

            val isOfficeDeliverable = isOfficeDeliverableExtension(file.fileName)
            val isPreviewableDoc = isDocumentPreviewExtension(file.fileName) && (
                file.matchedDiffFile != null ||
                    file.matchedWorktreePath != null ||
                    file.relativePath.isNotBlank() ||
                    isAgentArtifactSubpath(file.decodedPath)
                )
            val canPreviewArtifact = isOfficeDeliverable || isPreviewableDoc
            val artifactPath = file.attachPath.ifBlank { file.displayPath }
            val actionRows = buildList<@Composable (index: Int, count: Int) -> Unit> {
                if (canPreviewArtifact && onPreviewArtifact != null) {
                    add { index, count ->
                        SkeinSegmentedRow(
                            shape = skeinSegmentShape(index, count),
                            modifier = Modifier.skeinInsetGroupBorder(
                                index = index,
                                count = count,
                                borderColor = tokens.hairlineBorder,
                            ),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                            onClick = {
                                onDismiss()
                                onPreviewArtifact(artifactPath)
                            },
                            showBottomDivider = index < count - 1,
                            dividerStartIndent = 46.dp,
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 28.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Visibility,
                                    contentDescription = null,
                                    tint = colors.accent,
                                    modifier = Modifier.size(20.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.markdown_file_link_open_artifact),
                                    color = colors.text,
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.SemiBold,
                                    modifier = Modifier.weight(1f),
                                )
                                Icon(
                                    imageVector = Icons.Outlined.ChevronRight,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                    }
                }
                if (onShareArtifact != null && (canPreviewArtifact || file.matchedWorktreePath != null || file.relativePath.isNotBlank())) {
                    add { index, count ->
                        SkeinSegmentedRow(
                            shape = skeinSegmentShape(index, count),
                            modifier = Modifier.skeinInsetGroupBorder(
                                index = index,
                                count = count,
                                borderColor = tokens.hairlineBorder,
                            ),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                            onClick = {
                                onDismiss()
                                onShareArtifact(artifactPath)
                            },
                            showBottomDivider = index < count - 1,
                            dividerStartIndent = 46.dp,
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 28.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Share,
                                    contentDescription = null,
                                    tint = colors.accent,
                                    modifier = Modifier.size(20.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.markdown_file_link_share_file),
                                    color = colors.text,
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.Medium,
                                    modifier = Modifier.weight(1f),
                                )
                                Icon(
                                    imageVector = Icons.AutoMirrored.Outlined.OpenInNew,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(17.dp),
                                )
                            }
                        }
                    }
                }
                if (allowOpenInDiff && diffFile != null && !diffFile.binary) {
                    add { index, count ->
                        SkeinSegmentedRow(
                            shape = skeinSegmentShape(index, count),
                            modifier = Modifier.skeinInsetGroupBorder(
                                index = index,
                                count = count,
                                borderColor = tokens.hairlineBorder,
                            ),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                            onClick = {
                                onDismiss()
                                onOpenInDiff(diffFile.path)
                            },
                            showBottomDivider = index < count - 1,
                            dividerStartIndent = 46.dp,
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 28.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Icon(
                                    imageVector = Icons.AutoMirrored.Outlined.CompareArrows,
                                    contentDescription = null,
                                    tint = colors.accent,
                                    modifier = Modifier.size(20.dp),
                                )
                                Text(
                                    text = skeinString(SkeinStr.markdown_file_link_open_diff),
                                    color = colors.text,
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.Medium,
                                    modifier = Modifier.weight(1f),
                                )
                                Icon(
                                    imageVector = Icons.Outlined.ChevronRight,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                        }
                    }
                }

                if (canAttachToComposer) {
                    add { index, count ->
                        SkeinSegmentedRow(
                            shape = skeinSegmentShape(index, count),
                            modifier = Modifier.skeinInsetGroupBorder(
                                index = index,
                                count = count,
                                borderColor = tokens.hairlineBorder,
                            ),
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                            onClick = {
                                onAttachToComposer(file)
                                attachedFeedback = true
                            },
                            showBottomDivider = index < count - 1,
                            dividerStartIndent = 46.dp,
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .defaultMinSize(minHeight = 28.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(12.dp),
                            ) {
                                Icon(
                                    imageVector = if (attachedFeedback) Icons.Outlined.Check else Icons.Outlined.AttachFile,
                                    contentDescription = null,
                                    tint = if (attachedFeedback) colors.badgeSuccess else colors.accent,
                                    modifier = Modifier.size(20.dp),
                                )
                                Text(
                                    text = skeinString(
                                        if (attachedFeedback) {
                                            SkeinStr.markdown_file_link_attached_feedback
                                        } else {
                                            SkeinStr.markdown_file_link_attach_composer
                                        },
                                    ),
                                    color = if (attachedFeedback) colors.badgeSuccess else colors.text,
                                    style = MaterialTheme.typography.bodyMedium,
                                    fontWeight = FontWeight.Medium,
                                    modifier = Modifier.weight(1f),
                                )
                            }
                        }
                    }
                }

                add { index, count ->
                    SkeinSegmentedRow(
                        shape = skeinSegmentShape(index, count),
                        modifier = Modifier.skeinInsetGroupBorder(
                            index = index,
                            count = count,
                            borderColor = tokens.hairlineBorder,
                        ),
                        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                        onClick = {
                            clipboard.copyText("file_path", file.copyTarget)
                            copied = true
                        },
                        showBottomDivider = index < count - 1,
                        dividerStartIndent = 46.dp,
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .defaultMinSize(minHeight = 28.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            Icon(
                                imageVector = if (copied) Icons.Outlined.Check else Icons.Outlined.ContentCopy,
                                contentDescription = null,
                                tint = if (copied) colors.badgeSuccess else colors.textMuted,
                                modifier = Modifier.size(20.dp),
                            )
                            Text(
                                text = skeinString(
                                    if (copied) SkeinStr.common_copied else SkeinStr.markdown_file_link_copy_path,
                                ),
                                color = if (copied) colors.badgeSuccess else colors.text,
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = FontWeight.Medium,
                                modifier = Modifier.weight(1f),
                            )
                        }
                    }
                }
            }

            Column(
                modifier = Modifier.fillMaxWidth(),
                verticalArrangement = Arrangement.spacedBy(SkeinSegmentedGap),
            ) {
                actionRows.forEachIndexed { index, renderRow ->
                    renderRow(index, actionRows.size)
                }
            }
        }
    }
}

@Composable
private fun OptimisticBubbleCard(
    message: OptimisticMessage,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
    searchQuery: String = "",
    hostId: String = "",
    projectId: String = "",
    worktreeId: String = "",
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
    onLoadWorkspaceImage: (suspend (String) -> ByteArray?)? = null,
    onOpenSession: ((String) -> Unit)? = null,
    onInspectFileAttachment: ((ContextAttachment) -> Unit)? = null,
    onInspectAnnotation: ((InlineAnnotation) -> Unit)? = null,
) {
    UserChatBubbleCard(
        text = message.text,
        steered = message.kind == ProtocolConstants.OPTIMISTIC_TURN_STEER,
        attachments = message.attachments,
        annotations = message.annotations,
        searchQuery = searchQuery,
        hostId = hostId,
        projectId = projectId,
        worktreeId = worktreeId,
        linkContext = linkContext,
        onLoadWorkspaceImage = onLoadWorkspaceImage,
        onOpenSession = onOpenSession,
        onInspectFileAttachment = onInspectFileAttachment,
        onInspectAnnotation = onInspectAnnotation,
        isPending = !message.deliveryFailed,
        deliveryFailed = message.deliveryFailed,
        onRetry = onRetry,
        onDismiss = onDismiss,
    )
}

// -----------------------------------------------------------------------------
// Draft Project Mode Workspace
// -----------------------------------------------------------------------------

internal fun resolveDraftSubmittingOptimisticMessage(
    hasProjects: Boolean,
    draft: DraftSessionState?,
): OptimisticMessage? {
    if (!hasProjects || draft == null || !draft.isSubmitting || draft.prompt.isBlank()) {
        return null
    }
    return OptimisticMessage(
        clientMsgId = "draft-pending",
        kind = ProtocolConstants.OPTIMISTIC_TURN_START,
        text = draft.prompt,
        attachments = draft.attachments,
        deliveryFailed = false,
    )
}

@Composable
private fun DraftWorkspaceContent(
    draft: DraftSessionState?,
    harnesses: List<HarnessInfo> = emptyList(),
    roles: List<ResolvedModelRole> = emptyList(),
    onEnsureRolesLoaded: () -> Unit = {},
    projectName: String,
    hostName: String,
    hostPhase: String,
    branchLabel: String,
    hasProjects: Boolean,
    draftContextKey: String = "draft-composer",
    composerExternalEditSeq: Long = 0L,
    isGitProject: Boolean = true,
    isMovingWorktree: Boolean = false,
    isCreatingWorktree: Boolean = false,
    movingBranchLabel: String = "",
    composerValue: TextFieldValue,
    attachments: List<ContextAttachment>,
    attachmentError: String?,
    worktreeFiles: List<String>,
    projectSessions: List<Session>,
    projectId: String,
    peerPresences: Map<String, PeerPresence>,
    worktrees: List<WorktreeInfo>,
    dismissedAutocompleteText: String?,
    onDismissAutocomplete: () -> Unit,
    onValueChange: (TextFieldValue) -> Unit,
    onAddAttachment: (String) -> Unit,
    onAddSessionAttachment: (Session) -> Unit,
    onRemoveAttachment: (ContextAttachment) -> Unit,
    onDismissAttachmentError: () -> Unit,
    onPasteAttachments: (List<ContextAttachment>) -> Unit = {},
    onAttachmentError: (String) -> Unit = {},
    onOpenAttachSheet: () -> Unit,
    onSubmitDraft: () -> Unit,
    onOpenProjectModal: () -> Unit,
    onOpenAccessSheet: () -> Unit,
    onOpenWhereSheet: () -> Unit,
    onOpenModelSheet: () -> Unit,
    composerExpanded: Boolean = false,
    onComposerExpandedChange: (Boolean) -> Unit = {},
    hasActiveSheet: Boolean = false,
    onTypingActivity: () -> Unit = {},
    onInputFocusLost: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val harness = draft?.harness ?: ProtocolConstants.HARNESS_CODEX
    val accessMode = draft?.accessMode ?: ProtocolConstants.ACCESS_FULL_AUTO
    val isPlan = accessMode == ProtocolConstants.ACCESS_PLAN
    val baseAccess = if (isPlan) {
        draft?.nonPlanAccessMode?.takeIf { it.isNotBlank() && it != ProtocolConstants.ACCESS_PLAN }
            ?: ProtocolConstants.ACCESS_FULL_AUTO
    } else {
        accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO }
    }
    val density = LocalDensity.current
    var dockHeight by remember { mutableStateOf(132.dp) }

    val pendingDraftMessage = resolveDraftSubmittingOptimisticMessage(
        hasProjects = hasProjects,
        draft = draft,
    )

    Box(modifier = modifier) {
        if (pendingDraftMessage != null) {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(
                    start = 16.dp,
                    end = 16.dp,
                    top = 12.dp,
                    bottom = dockHeight + 28.dp,
                ),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                item(key = pendingDraftMessage.clientMsgId) {
                    OptimisticBubbleCard(
                        message = pendingDraftMessage,
                        onRetry = {},
                        onDismiss = {},
                        hostId = draft?.hostId.orEmpty(),
                        projectId = draft?.projectId.orEmpty(),
                        worktreeId = draft?.worktreeId.orEmpty(),
                    )
                }
                if (isGitProject && draft?.createWorktree == true) {
                    item(key = "draft-creating-worktree-pill") {
                        DraftCreatingWorktreePill(branchName = draft.branch.trim())
                    }
                }
                item(key = TIMELINE_BOTTOM_ANCHOR_KEY) {
                    TimelineLiveStatusBar(
                        status = remember {
                            TimelineLiveStatusFallback.resolve(
                                TimelineLiveStatusInput(isStartingSession = true),
                            )
                        },
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(top = 2.dp, bottom = 4.dp),
                    )
                }
            }
        } else {
            BoxWithConstraints(
                modifier = Modifier
                    .fillMaxSize()
                    .padding(start = 20.dp, end = 20.dp, top = 20.dp, bottom = dockHeight + 24.dp),
                contentAlignment = Alignment.Center,
            ) {
                if (!hasProjects) {
                    SkeinEmptyState(
                        icon = Icons.Outlined.FolderOpen,
                        title = skeinString(SkeinStr.project_empty_landing_title),
                        body = skeinString(SkeinStr.project_empty_landing_body),
                        mascot = SkeinMascot.Welcome,
                        action = {
                            val openInteraction = remember { MutableInteractionSource() }
                            Button(
                                onClick = onOpenProjectModal,
                                interactionSource = openInteraction,
                                modifier = Modifier
                                    .defaultMinSize(minHeight = 46.dp)
                                    .skeinPressScale(openInteraction, pressedScale = 0.96f),
                                shape = RoundedCornerShape(12.dp),
                                colors = skeinPrimaryButtonColors(
                                    containerColor = tokens.primaryBtnBg,
                                    contentColor = tokens.primaryBtnText,
                                ),
                            ) {
                                Text(
                                    text = skeinString(SkeinStr.sidebar_open_project),
                                    style = MaterialTheme.typography.labelLarge,
                                    fontWeight = FontWeight.SemiBold,
                                )
                            }
                        },
                    )
                } else {
                    val windowHeightDp = LocalSkeinWindowHeightDp.current
                    val localMaxHeight = if (constraints.hasBoundedHeight) maxHeight.value else null
                    val showDraftMascot = draft?.isSubmitting != true && shouldShowMascot(
                        mascot = SkeinMascot.Welcome,
                        availableHeightDp = localMaxHeight,
                        windowHeightDp = windowHeightDp,
                    )
                    if (draft?.isSubmitting == true) {
                        val compactStage = (windowHeightDp != null && windowHeightDp > 0f && windowHeightDp < MASCOT_COMPACT_WINDOW_HEIGHT_DP) ||
                            (localMaxHeight != null && localMaxHeight > 0f && localMaxHeight < MASCOT_EMPTY_MIN_HEIGHT_DP)
                        val stageMascotSize = if (compactStage) {
                            MascotStartingStageCompactSize
                        } else {
                            MascotStartingStageSize
                        }
                        val statusText = if (isGitProject && draft.createWorktree) {
                            val branchName = draft.branch.trim()
                            if (branchName.isNotBlank()) {
                                skeinString(SkeinStr.draft_creating_named_worktree_status, branchName)
                            } else {
                                skeinString(SkeinStr.draft_creating_worktree_status)
                            }
                        } else {
                            skeinString(SkeinStr.draft_starting_session, harnessShortName(harness))
                        }
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .semantics(mergeDescendants = true) {
                                    contentDescription = statusText
                                },
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(Space3),
                        ) {
                            MascotWorkingLoadingIndicator(
                                size = stageMascotSize,
                                contentDescription = null,
                            )
                            Text(
                                text = statusText,
                                color = colors.text,
                                style = MaterialTheme.typography.bodyMedium,
                                fontWeight = FontWeight.Medium,
                                textAlign = TextAlign.Center,
                            )
                        }
                    } else {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(Space4),
                        ) {
                            if (showDraftMascot) {
                                SkeinMascotImage(
                                    mascot = SkeinMascot.Welcome,
                                    height = MASCOT_TIMELINE_HEIGHT_DP.dp,
                                )
                            }
                            Surface(
                                modifier = Modifier.fillMaxWidth(),
                                shape = RoundedCornerShape(14.dp),
                                color = SkeinTheme.cardBg,
                                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
                            ) {
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(16.dp),
                                    verticalArrangement = Arrangement.spacedBy(10.dp),
                                ) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                                    ) {
                                        SkeinHarnessTile(
                                            harness = harness,
                                            projectName = projectName.ifBlank { harnessShortName(harness) },
                                            size = 32.dp,
                                        )
                                        Column(modifier = Modifier.weight(1f)) {
                                            Text(
                                                text = skeinString(SkeinStr.draft_thread_title),
                                                color = colors.text,
                                                style = MaterialTheme.typography.titleMedium,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                            if (hostName.isNotBlank()) {
                                                Text(
                                                    text = "${skeinString(SkeinStr.where_host_label)}: $hostName",
                                                    color = colors.textMuted,
                                                    style = MaterialTheme.typography.bodySmall,
                                                    maxLines = 1,
                                                    overflow = TextOverflow.Ellipsis,
                                                )
                                            }
                                        }
                                    }
                                    val resolvedProjectName = projectName.ifBlank { skeinString(SkeinStr.sidebar_no_project) }
                                    val readyHintText = if (isGitProject) {
                                        skeinString(
                                            SkeinStr.draft_ready_hint,
                                            resolvedProjectName,
                                            branchLabel.ifBlank { "main" },
                                            harnessShortName(harness),
                                        )
                                    } else {
                                        skeinString(
                                            SkeinStr.draft_ready_hint_folder,
                                            resolvedProjectName,
                                            harnessShortName(harness),
                                        )
                                    }
                                    Text(
                                        text = readyHintText,
                                        color = colors.textMuted,
                                        style = MaterialTheme.typography.bodyMedium,
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }

        SkeinBottomGradientScrim(
            height = dockHeight,
            fadeHeight = 44.dp,
            color = if (colors.isDark) colors.background else colors.surface,
        )

        val composerTextFieldState = remember(draftContextKey) {
            TextFieldState(
                initialText = composerValue.text,
                initialSelection = composerValue.selection,
            )
        }
        val rawTrigger = remember(composerValue.text, composerValue.selection, composerValue.composition) {
            val cursor = resolveAutocompleteCursor(composerValue)
            detectAutocompleteTrigger(composerValue.text, cursor, composerValue.composition)
        }
        val activeTrigger = if (dismissedAutocompleteText == composerValue.text || rawTrigger.kind == AutocompleteKind.COMMANDS) {
            rawTrigger.copy(kind = AutocompleteKind.NONE)
        } else {
            rawTrigger
        }
        val currentOnEnsureRolesLoaded by rememberUpdatedState(onEnsureRolesLoaded)
        LaunchedEffect(activeTrigger.kind == AutocompleteKind.FILES, roles.isEmpty()) {
            if (activeTrigger.kind == AutocompleteKind.FILES && roles.isEmpty()) {
                currentOnEnsureRolesLoaded()
            }
        }

        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth()
                .onSizeChanged { dockHeight = with(density) { it.height.toDp() } }
                .imePadding()
                .navigationBarsPadding()
                .padding(bottom = 8.dp),
        ) {
            ComposerAutocompleteTray(
                trigger = activeTrigger,
                worktreeFiles = worktreeFiles,
                modifiedFiles = emptySet(),
                commands = emptyList(),
                onSelectFile = { filePath ->
                    val replacement = if (filePath.any { it.isWhitespace() }) {
                        "${formatFileMentionToken(filePath)} "
                    } else {
                        ""
                    }
                    val nextValue = applyAutocompleteSelectionToTextFieldState(
                        textFieldState = composerTextFieldState,
                        fallbackValue = composerValue,
                        fallbackTrigger = activeTrigger,
                        replacement = replacement,
                    ) ?: return@ComposerAutocompleteTray
                    onAddAttachment(filePath)
                    onValueChange(nextValue)
                },
                onSelectCommand = {},
                onDismiss = onDismissAutocomplete,
                projectSessions = projectSessions,
                currentSessionId = null,
                projectId = projectId,
                peerPresences = peerPresences,
                worktrees = worktrees,
                onSelectSession = { targetSession ->
                    val nextValue = applyAutocompleteSelectionToTextFieldState(
                        textFieldState = composerTextFieldState,
                        fallbackValue = composerValue,
                        fallbackTrigger = activeTrigger,
                        replacement = "",
                    ) ?: return@ComposerAutocompleteTray
                    onAddSessionAttachment(targetSession)
                    onValueChange(nextValue)
                },
                roles = roles,
                isGitProject = isGitProject,
                onSelectRole = { selectedRole ->
                    val canonical = ModelRoleRules.canonicalRoleName(selectedRole.name)
                    if (canonical.isNotEmpty()) {
                        val nextValue = applyAutocompleteSelectionToTextFieldState(
                            textFieldState = composerTextFieldState,
                            fallbackValue = composerValue,
                            fallbackTrigger = activeTrigger,
                            replacement = "@$canonical ",
                        ) ?: return@ComposerAutocompleteTray
                        onValueChange(nextValue)
                    }
                },
            )

            val draftContextUsage = remember(harness, draft?.model, harnesses) {
                ContextWindowFallback.computeSessionContextUsage(
                    harness = harness,
                    modelId = draft?.model.orEmpty(),
                    harnesses = harnesses,
                    timeline = null,
                    isRunning = false,
                )
            }

            val draftAttachmentsSnapshot = attachments.toList()
            val lightweightDraftMentionLookup = remember(
                projectSessions,
                projectId,
                roles,
                draftAttachmentsSnapshot,
            ) {
                buildComposerMentionLookup(
                    sessions = projectSessions,
                    roles = roles,
                    worktreeFiles = emptyList(),
                    modifiedFiles = emptySet(),
                    attachments = draftAttachmentsSnapshot,
                    currentSessionId = null,
                    projectId = projectId,
                )
            }
            val draftMentionLookup by produceState(
                initialValue = lightweightDraftMentionLookup,
                key1 = lightweightDraftMentionLookup,
                key2 = worktreeFiles,
            ) {
                if (worktreeFiles.isEmpty()) {
                    value = lightweightDraftMentionLookup
                    return@produceState
                }
                value = withContext(Dispatchers.Default) {
                    buildComposerMentionLookup(
                        sessions = projectSessions,
                        roles = roles,
                        worktreeFiles = worktreeFiles,
                        modifiedFiles = emptySet(),
                        attachments = draftAttachmentsSnapshot,
                        currentSessionId = null,
                        projectId = projectId,
                    )
                }
            }

            ExplicitFourVerbComposer(
                value = composerValue,
                externalTextFieldState = composerTextFieldState,
                externalEditSeq = composerExternalEditSeq,
                attachments = attachments,
                attachmentError = attachmentError,
                mentionLookup = draftMentionLookup,
                hostName = hostName,
                hostPhase = hostPhase,
                isRunning = false,
                canSteer = false,
                supportsCancel = false,
                isSubmittingDraft = draft?.isSubmitting == true,
                isDraftMode = true,
                baseAccessMode = baseAccess,
                isPlanMode = isPlan,
                isGitProject = isGitProject,
                branchLabel = if (isGitProject) branchLabel.ifBlank { "main" } else "",
                isNewWorktreeDraft = isGitProject && draft?.createWorktree == true,
                isMovingWorktree = isGitProject && isMovingWorktree,
                isCreatingWorktree = isGitProject && isCreatingWorktree,
                movingBranchLabel = if (isGitProject) movingBranchLabel else "",
                harness = harness,
                modelLabel = draft?.model.orEmpty(),
                effort = draft?.reasoningEffort.orEmpty(),
                contextUsage = draftContextUsage,
                composerExpanded = composerExpanded,
                onComposerExpandedChange = onComposerExpandedChange,
                hasActiveSheet = hasActiveSheet,
                onTypingActivity = onTypingActivity,
                onInputFocusLost = onInputFocusLost,
                onValueChange = onValueChange,
                onRemoveAttachment = onRemoveAttachment,
                onDismissAttachmentError = onDismissAttachmentError,
                onPasteAttachments = onPasteAttachments,
                onAttachmentError = onAttachmentError,
                onOpenAttachSheet = onOpenAttachSheet,
                onSendOrSteer = onSubmitDraft,
                onQueueTurn = {},
                onStopTurn = {},
                onOpenAccessSheet = onOpenAccessSheet,
                onOpenWhereSheet = onOpenWhereSheet,
                onOpenModelSheet = onOpenModelSheet,
            )
        }
    }
}

// -----------------------------------------------------------------------------
// Explicit 4-Verb Floating Composer + 3 BottomSheet Trigger Chips
// -----------------------------------------------------------------------------

internal enum class ComposerPrimaryAction {
    SEND,
    STEER,
    QUEUE,
}

internal data class ComposerActionPresentation(
    val mode: ComposerPrimaryAction,
    val primaryLabelKey: String,
    val placeholderKey: String,
    val showSecondaryQueueAction: Boolean,
    val showAutoSteerHint: Boolean,
)

internal fun resolveComposerActionPresentation(
    isRunning: Boolean,
    backgroundActive: Boolean = false,
    canSteer: Boolean,
): ComposerActionPresentation = when {
    isRunning && canSteer -> ComposerActionPresentation(
        mode = ComposerPrimaryAction.STEER,
        primaryLabelKey = SkeinStr.timeline_action_steer,
        placeholderKey = SkeinStr.timeline_composer_steer_placeholder,
        showSecondaryQueueAction = true,
        showAutoSteerHint = false,
    )
    isRunning && !canSteer -> ComposerActionPresentation(
        mode = ComposerPrimaryAction.QUEUE,
        primaryLabelKey = SkeinStr.composer_action_queue,
        placeholderKey = SkeinStr.composer_placeholder_auto_steer,
        showSecondaryQueueAction = false,
        showAutoSteerHint = true,
    )
    else -> ComposerActionPresentation(
        mode = ComposerPrimaryAction.SEND,
        primaryLabelKey = SkeinStr.timeline_action_send,
        placeholderKey = SkeinStr.timeline_composer_placeholder,
        showSecondaryQueueAction = false,
        showAutoSteerHint = false,
    )
}

/**
 * Pure state predicate for the foldable 48dp concentric pill composer (User Decision A3).
 *
 * The composer rests in its collapsed 48dp concentric pill when not explicitly expanded,
 * unfocused, carrying no draft text or attachments, with no active composer sheet, not
 * submitting a draft, and showing no attachment error banner.
 */
internal fun isComposerCollapsedPill(
    composerExpanded: Boolean,
    inputFocused: Boolean,
    text: String,
    hasAttachments: Boolean,
    hasActiveSheet: Boolean,
    isSubmittingDraft: Boolean = false,
    hasAttachmentError: Boolean = false,
    hasComposition: Boolean = false,
): Boolean = !composerExpanded &&
    !inputFocused &&
    !hasComposition &&
    text.isBlank() &&
    !hasAttachments &&
    !hasActiveSheet &&
    !isSubmittingDraft &&
    !hasAttachmentError

/**
 * Pure guard for delayed auto-collapse after input focus loss so whitespace-only drafts
 * or active IME marked-text composition never unmount `BasicTextField`.
 */
internal fun shouldAutoCollapseComposer(
    inputFocused: Boolean,
    hadFocusSinceExpand: Boolean,
    hasText: Boolean,
    hasComposition: Boolean,
    hasAttachments: Boolean,
    hasActiveSheet: Boolean,
    isSubmittingDraft: Boolean = false,
    hasAttachmentError: Boolean = false,
): Boolean = !inputFocused &&
    hadFocusSinceExpand &&
    !hasText &&
    !hasComposition &&
    !hasAttachments &&
    !hasActiveSheet &&
    !isSubmittingDraft &&
    !hasAttachmentError

private enum class ComposerButtonVisual {
    STARTING,
    STOP,
    QUEUE,
    STEER,
    INTERRUPT,
    SEND,
}

@Composable
private fun DraftCreatingWorktreePill(
    branchName: String,
    modifier: Modifier = Modifier,
) {
    val colors = SkeinTheme.colors
    val label = if (branchName.isNotBlank()) {
        skeinString(SkeinStr.draft_creating_named_worktree_status, branchName)
    } else {
        skeinString(SkeinStr.draft_creating_worktree_status)
    }
    Surface(
        modifier = modifier,
        shape = CircleShape,
        color = colors.activeControlTint.copy(alpha = 0.14f),
        border = BorderStroke(0.5.dp, colors.activeControlTint.copy(alpha = 0.30f)),
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 12.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            MascotWorkingLoadingIndicator(
                size = MascotStartingChipSize,
                contentDescription = null,
            )
            Text(
                text = label,
                color = colors.activeControlTint,
                style = MaterialTheme.typography.bodySmall,
                fontWeight = FontWeight.Medium,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

@Composable
private fun ExplicitFourVerbComposer(
    value: TextFieldValue,
    attachments: List<ContextAttachment>,
    attachmentError: String?,
    @Suppress("UNUSED_PARAMETER") hostName: String,
    @Suppress("UNUSED_PARAMETER") hostPhase: String,
    isRunning: Boolean,
    backgroundActive: Boolean = false,
    canSteer: Boolean,
    supportsCancel: Boolean,
    isSubmittingDraft: Boolean,
    isDraftMode: Boolean,
    baseAccessMode: String,
    isPlanMode: Boolean,
    branchLabel: String,
    isNewWorktreeDraft: Boolean,
    harness: String,
    modelLabel: String,
    effort: String,
    onValueChange: (TextFieldValue) -> Unit,
    onRemoveAttachment: (ContextAttachment) -> Unit,
    onDismissAttachmentError: () -> Unit,
    onOpenAttachSheet: () -> Unit,
    onSendOrSteer: () -> Unit,
    onQueueTurn: () -> Unit,
    onStopTurn: () -> Unit,
    onOpenAccessSheet: () -> Unit,
    onOpenWhereSheet: () -> Unit,
    onOpenModelSheet: () -> Unit,
    onInterruptAndSend: () -> Unit = onSendOrSteer,
    onPasteAttachments: (List<ContextAttachment>) -> Unit = {},
    onAttachmentError: (String) -> Unit = {},
    contextUsage: ContextWindowUsage? = null,
    isGitProject: Boolean = true,
    isMovingWorktree: Boolean = false,
    isCreatingWorktree: Boolean = false,
    movingBranchLabel: String = "",
    mentionLookup: MentionLookup = MentionLookup.Empty,
    composerExpanded: Boolean = false,
    onComposerExpandedChange: (Boolean) -> Unit = {},
    hasActiveSheet: Boolean = false,
    onTypingActivity: () -> Unit = {},
    onStepPromptHistoryUp: (String, TextRange) -> String? = { _, _ -> null },
    onStepPromptHistoryDown: (String, TextRange) -> String? = { _, _ -> null },
    onPromptHistoryCursorMoved: () -> Unit = {},
    onInputFocusLost: () -> Unit = {},
    externalTextFieldState: TextFieldState? = null,
    externalEditSeq: Long = 0L,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val reducedMotion = rememberReducedMotion()
    var inputFocused by remember { mutableStateOf(false) }
    var pendingFocusRequest by remember { mutableStateOf(false) }
    var hadFocusSinceExpand by remember { mutableStateOf(false) }
    val inputFocusRequester = remember { FocusRequester() }
    val textFieldState = externalTextFieldState ?: remember {
        TextFieldState(
            initialText = value.text,
            initialSelection = value.selection,
        )
    }
    val currentValue by rememberUpdatedState(value)
    val currentAttachments by rememberUpdatedState(attachments)
    val currentOnValueChange by rememberUpdatedState(onValueChange)
    val currentOnTypingActivity by rememberUpdatedState(onTypingActivity)
    val currentOnStepPromptHistoryUp by rememberUpdatedState(onStepPromptHistoryUp)
    val currentOnStepPromptHistoryDown by rememberUpdatedState(onStepPromptHistoryDown)
    val currentOnPromptHistoryCursorMoved by rememberUpdatedState(onPromptHistoryCursorMoved)
    val currentOnInputFocusLost by rememberUpdatedState(onInputFocusLost)
    var lastAppliedExternalEditSeq by remember(textFieldState) { mutableLongStateOf(externalEditSeq) }
    var isProgrammaticEditing by remember(textFieldState) { mutableStateOf(false) }

    // One-way external edit sync: ONLY apply programmatic mutations (clear on send,
    // explicit draft discard, failed draft restore, image-mention insert/renumber,
    // `@`/`/` attach-sheet insert). Normal user typing NEVER echoes back through
    // `textFieldState.edit { replace(...) }`, eliminating mid-IME marked-text corruption.
    LaunchedEffect(textFieldState, externalEditSeq) {
        if (externalEditSeq <= 0L || externalEditSeq == lastAppliedExternalEditSeq) {
            return@LaunchedEffect
        }
        lastAppliedExternalEditSeq = externalEditSeq
        if (isProgrammaticEditing) return@LaunchedEffect
        val target = currentValue
        val currentText = textFieldState.text.toString()
        val currentSel = textFieldState.selection
        val targetSel = TextRange(
            target.selection.start.coerceIn(0, target.text.length),
            target.selection.end.coerceIn(0, target.text.length),
        )
        if (currentText == target.text && currentSel == targetSel && textFieldState.composition == null) {
            return@LaunchedEffect
        }
        isProgrammaticEditing = true
        try {
            textFieldState.edit {
                if (asCharSequence().toString() != target.text) {
                    replace(0, length, target.text)
                }
                selection = TextRange(
                    targetSel.start.coerceIn(0, length),
                    targetSel.end.coerceIn(0, length),
                )
            }
        } finally {
            isProgrammaticEditing = false
        }
    }

    LaunchedEffect(textFieldState) {
        snapshotFlow {
            Triple(
                textFieldState.text.toString(),
                textFieldState.selection,
                textFieldState.composition,
            )
        }.collect { (text, selection, composition) ->
            val cur = currentValue
            if (text != cur.text || selection != cur.selection || composition != cur.composition) {
                if (text != cur.text) {
                    currentOnTypingActivity()
                } else if (selection != cur.selection) {
                    currentOnPromptHistoryCursorMoved()
                }
                currentOnValueChange(
                    TextFieldValue(
                        text = text,
                        selection = selection,
                        composition = composition,
                    ),
                )
            }
        }
    }
    var contextDetailExpanded by remember(isDraftMode) { mutableStateOf(false) }
    // When running:
    // - canSteer == true: default is STEER; toggling switches to QUEUE.
    // - canSteer == false && supportsCancel: default is QUEUE; toggling switches to INTERRUPT & SEND.
    var useAlternateDelivery by remember(isRunning, canSteer, supportsCancel) { mutableStateOf(false) }

    val hasValidContextUsage = contextUsage != null && contextUsage.isValid
    val contextLevel = remember(contextUsage?.level) {
        ContextUsageLevel.fromWireValue(contextUsage?.level)
    }
    val animatedContextRatio by animateFloatAsState(
        targetValue = if (hasValidContextUsage) contextUsage!!.ratio.toFloat().coerceIn(0f, 1f) else 0f,
        animationSpec = SkeinMotion.defaultEffectsSpec(reducedMotion),
        label = "composer-context-ratio",
    )
    val animatedContextFillColor by animateColorAsState(
        targetValue = contextUsageFillColor(contextLevel, tokens),
        animationSpec = SkeinMotion.fastEffectsSpec(reducedMotion),
        label = "composer-context-fill",
    )
    val contextTrackColor = colors.textMuted.copy(alpha = 0.18f)

    val liveText = textFieldState.text
    val liveComposition = textFieldState.composition
    val hasLivePayload = liveText.isNotEmpty() || liveComposition != null || attachments.isNotEmpty()
    val hasPayload = liveText.isNotBlank() || attachments.isNotEmpty()
    val isCollapsedPill = isComposerCollapsedPill(
        composerExpanded = composerExpanded,
        inputFocused = inputFocused,
        text = liveText.toString(),
        hasAttachments = attachments.isNotEmpty(),
        hasActiveSheet = hasActiveSheet,
        isSubmittingDraft = isSubmittingDraft,
        hasAttachmentError = !attachmentError.isNullOrBlank(),
        hasComposition = liveComposition != null,
    ) && !hasLivePayload
    LaunchedEffect(inputFocused, hadFocusSinceExpand, hasActiveSheet, isSubmittingDraft, attachmentError) {
        if (!inputFocused && hadFocusSinceExpand && !hasActiveSheet && !isSubmittingDraft && attachmentError.isNullOrBlank()) {
            delay(180L)
            if (shouldAutoCollapseComposer(
                    inputFocused = inputFocused,
                    hadFocusSinceExpand = hadFocusSinceExpand,
                    hasText = textFieldState.text.isNotEmpty(),
                    hasComposition = textFieldState.composition != null,
                    hasAttachments = currentAttachments.isNotEmpty(),
                    hasActiveSheet = hasActiveSheet,
                    isSubmittingDraft = isSubmittingDraft,
                    hasAttachmentError = !attachmentError.isNullOrBlank(),
                )
            ) {
                onComposerExpandedChange(false)
            }
        }
    }
    LaunchedEffect(isCollapsedPill, pendingFocusRequest) {
        if (isCollapsedPill) {
            hadFocusSinceExpand = false
            inputFocused = false
        } else if (pendingFocusRequest) {
            pendingFocusRequest = false
            runCatching { inputFocusRequester.requestFocus() }
            keyboardController?.show()
        }
    }

    val canSubmitText = hasPayload && !isSubmittingDraft
    val presentation = resolveComposerActionPresentation(isRunning = isRunning, canSteer = canSteer)
    val canToggleDelivery = isRunning && (canSteer || supportsCancel)
    val effectiveInterruptMode = isRunning && !canSteer && supportsCancel && useAlternateDelivery
    val effectiveQueueMode = isRunning && ((!canSteer && !effectiveInterruptMode) || (canSteer && useAlternateDelivery))
    val placeholder = when {
        effectiveInterruptMode -> skeinString(SkeinStr.composer_placeholder_interrupt_send)
        isRunning && canSteer && useAlternateDelivery -> skeinString(SkeinStr.composer_placeholder_queue)
        else -> skeinString(presentation.placeholderKey)
    }

    val buttonVisual = when {
        isSubmittingDraft -> ComposerButtonVisual.STARTING
        isRunning && !hasPayload -> ComposerButtonVisual.STOP
        effectiveInterruptMode -> ComposerButtonVisual.INTERRUPT
        isRunning && effectiveQueueMode -> ComposerButtonVisual.QUEUE
        isRunning -> ComposerButtonVisual.STEER
        else -> ComposerButtonVisual.SEND
    }
    val maskColor = colors.text.copy(alpha = 1f)
    val focusAccent = if (colors.isDark) colors.accent else tokens.primaryBtnBg

    val modelChipLabel = buildString {
        append(modelLabel.ifBlank { harnessShortName(harness) })
        if (effort.isNotBlank()) {
            append(" · ")
            append(localizedEffortLabel(effort))
        }
    }

    val containerMotionModifier = Modifier
        .fillMaxWidth()
        .animateContentSize(
            animationSpec = if (reducedMotion) {
                snap()
            } else {
                SkeinMotion.intSizeSpatialSpec(reducedMotion = false)
            },
        )

    Column(modifier = containerMotionModifier) {
        if (isCollapsedPill) {
            // Collapsed 48dp Concentric Pill State (never auto-focuses keyboard on thread open)
            val pillHeight = SkeinTokens.MobileComposerPillHeight
            val pillInnerRadius = SkeinTokens.nestedRadius(pillHeight / 2, Space1)
            val pillInnerShape = RoundedCornerShape(pillInnerRadius)
            val pillPlaceholder = when {
                isRunning -> skeinString(SkeinStr.composer_pill_running_hint)
                backgroundActive -> skeinString(SkeinStr.composer_pill_background_hint)
                isDraftMode -> skeinString(SkeinStr.composer_pill_ask_placeholder)
                else -> skeinString(SkeinStr.composer_pill_reply_placeholder)
            }
            val expandAndFocus = {
                pendingFocusRequest = true
                onComposerExpandedChange(true)
            }

            Surface(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp)
                    .heightIn(min = pillHeight)
                    .drawComposerTopEdgeContextBar(
                        usage = contextUsage,
                        cornerRadius = pillHeight / 2,
                        trackColor = contextTrackColor,
                        fillColor = animatedContextFillColor,
                        animatedRatio = animatedContextRatio,
                    ),
                shape = RoundedCornerShape(SkeinTokens.RadiusPill),
                color = SkeinTheme.composerBg,
                border = BorderStroke(0.5.dp, tokens.hairlineBorder),
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = pillHeight),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    // Left 40dp concentric "+" button inside a 48dp touch target
                    val attachInteraction = remember { MutableInteractionSource() }
                    val attachCd = skeinString(SkeinStr.composer_attach_sheet_title)
                    Box(
                        modifier = Modifier
                            .size(pillHeight)
                            .clickable(
                                interactionSource = attachInteraction,
                                indication = null,
                                role = Role.Button,
                                onClick = onOpenAttachSheet,
                            )
                            .semantics { contentDescription = attachCd },
                        contentAlignment = Alignment.Center,
                    ) {
                        Box(
                            modifier = Modifier
                                .size(40.dp)
                                .skeinPressScale(attachInteraction, pressedScale = 0.92f)
                                .clip(pillInnerShape)
                                .background(tokens.secondaryBtnBg),
                            contentAlignment = Alignment.Center,
                        ) {
                            Icon(
                                imageVector = Icons.Outlined.Add,
                                contentDescription = null,
                                tint = colors.text,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    }

                    // Middle clickable prompt area (expands & focuses cleanly on explicit tap)
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .heightIn(min = pillHeight)
                            .clickable(
                                role = Role.Button,
                                onClick = expandAndFocus,
                            )
                            .padding(horizontal = Space2),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(Space2),
                    ) {
                        if (isRunning) {
                            BraidedThinkingIndicator(
                                color = tokens.statusWorking,
                                mutedColor = tokens.statusWorking.copy(alpha = 0.45f),
                                strokeWidthDp = glyphStrokeWeight(!colors.isDark),
                                modifier = Modifier.size(width = 16.dp, height = 11.dp),
                            )
                        } else if (backgroundActive) {
                            CalmBackgroundPresenceRing(
                                color = tokens.statusBackground,
                                size = 14.dp,
                            )
                        }
                        Text(
                            text = pillPlaceholder,
                            color = when {
                                isRunning -> colors.text
                                backgroundActive -> tokens.statusBackground
                                else -> colors.textMuted
                            },
                            style = SkeinTheme.chatStyle(SkeinChatTypography.composerInput).copy(
                                fontWeight = if (isRunning || backgroundActive) FontWeight.Medium else FontWeight.Normal,
                            ),
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                    }

                    // Right 40dp concentric Stop / Expand-Send button inside a 48dp touch target
                    val pillRightInteraction = remember { MutableInteractionSource() }
                    val isPillStop = isRunning && supportsCancel
                    val pillRightCd = if (isPillStop) {
                        skeinString(SkeinStr.timeline_action_stop)
                    } else {
                        skeinString(SkeinStr.timeline_action_send)
                    }
                    Box(
                        modifier = Modifier
                            .size(pillHeight)
                            .clickable(
                                interactionSource = pillRightInteraction,
                                indication = null,
                                role = Role.Button,
                                onClick = {
                                    if (isPillStop) {
                                        onStopTurn()
                                    } else {
                                        expandAndFocus()
                                    }
                                },
                            )
                            .semantics { contentDescription = pillRightCd },
                        contentAlignment = Alignment.Center,
                    ) {
                        Box(
                            modifier = Modifier
                                .size(40.dp)
                                .skeinPressScale(pillRightInteraction, pressedScale = 0.92f)
                                .clip(pillInnerShape)
                                .background(
                                    if (isPillStop) tokens.primaryBtnBg else tokens.secondaryBtnBg,
                                ),
                            contentAlignment = Alignment.Center,
                        ) {
                            if (isPillStop) {
                                Box(
                                    modifier = Modifier
                                        .size(11.dp)
                                        .clip(RoundedCornerShape(2.5.dp))
                                        .background(tokens.primaryBtnText),
                                )
                            } else {
                                Icon(
                                    imageVector = Icons.Outlined.ArrowUpward,
                                    contentDescription = null,
                                    tint = colors.textMuted,
                                    modifier = Modifier.size(17.dp),
                                )
                            }
                        }
                    }
                }
            }
            return@Column
        }

        // 1. Redesigned non-scrolling top metadata bar: Access Mode (+ Plan) + Branch/Worktree | Percentage-only Context Readout
        ComposerTopMetaRow(
            baseAccessMode = baseAccessMode,
            isPlanMode = isPlanMode,
            isGitProject = isGitProject,
            branchLabel = branchLabel,
            isNewWorktreeDraft = isNewWorktreeDraft,
            contextUsage = contextUsage,
            contextDetailExpanded = contextDetailExpanded,
            onOpenAccessSheet = onOpenAccessSheet,
            onOpenWhereSheet = onOpenWhereSheet,
            onToggleContextDetail = { contextDetailExpanded = !contextDetailExpanded },
            isMovingWorktree = isMovingWorktree,
            isCreatingWorktree = isCreatingWorktree,
            movingBranchLabel = movingBranchLabel,
            isStartingSessionWorktree = isDraftMode && isSubmittingDraft && isCreatingWorktree,
        )

        // 2. Expanded Composer Card (SkeinTokens.RadiusComposer = 16.dp, OMP-in-Term top-edge context bar)
        Surface(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 12.dp)
                .drawComposerTopEdgeContextBar(
                    usage = contextUsage,
                    cornerRadius = SkeinTokens.RadiusComposer,
                    trackColor = contextTrackColor,
                    fillColor = animatedContextFillColor,
                    animatedRatio = animatedContextRatio,
                ),
            shape = RoundedCornerShape(SkeinTokens.RadiusComposer),
            color = SkeinTheme.composerBg,
            border = BorderStroke(
                width = if (inputFocused) 1.dp else 0.5.dp,
                color = if (inputFocused) {
                    focusAccent.copy(alpha = if (colors.isDark) 0.65f else 0.35f)
                } else {
                    tokens.hairlineBorder
                },
            ),
        ) {
            Column(
                modifier = Modifier.fillMaxWidth(),
            ) {
                if (hasValidContextUsage) {
                    ComposerContextDetailStrip(
                        usage = contextUsage!!,
                        visible = contextDetailExpanded,
                    )
                }
                AnimatedVisibility(
                    visible = !attachmentError.isNullOrBlank(),
                    enter = SkeinMotion.expandEnter(reducedMotion),
                    exit = SkeinMotion.collapseExit(reducedMotion),
                ) {
                    val errMessage = attachmentError.orEmpty()
                    Surface(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(start = 12.dp, end = 12.dp, top = 8.dp),
                        shape = RoundedCornerShape(8.dp),
                        color = tokens.statusFailed.copy(alpha = 0.12f),
                        border = BorderStroke(0.5.dp, tokens.statusFailed.copy(alpha = 0.35f)),
                    ) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(start = 10.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp),
                        ) {
                            Text(
                                text = errMessage,
                                color = tokens.statusFailed,
                                style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.5.sp),
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f),
                            )
                            SkeinTonalCircleButton(
                                icon = Icons.Outlined.Close,
                                contentDescription = skeinString(SkeinStr.common_dismiss),
                                onClick = onDismissAttachmentError,
                                size = 22.dp,
                                iconSize = 12.dp,
                                containerColor = Color.Transparent,
                                contentColor = tokens.statusFailed,
                            )
                        }
                    }
                }

                AnimatedVisibility(
                    visible = attachments.isNotEmpty(),
                    enter = SkeinMotion.expandEnter(reducedMotion),
                    exit = SkeinMotion.collapseExit(reducedMotion),
                ) {
                    val attachmentsSnapshot = attachments.toList()
                    val imageOrdinals = remember(attachmentsSnapshot) {
                        imageAttachmentOrdinals(attachmentsSnapshot)
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState())
                            .padding(start = 12.dp, end = 12.dp, top = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(SpaceTight),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        attachmentsSnapshot.forEachIndexed { index, att ->
                            val isSession = att.kind.equals(ProtocolConstants.ATTACHMENT_SESSION, ignoreCase = true)
                            val isRole = att.kind.equals(ProtocolConstants.CONTEXT_ATTACHMENT_ROLE, ignoreCase = true)
                            val base = when {
                                isSession -> att.content.trim().ifEmpty { att.path }
                                isRole -> ModelRoleRules.canonicalRoleName(att.path).ifEmpty { att.path.trim() }
                                else -> mentionPathDisplayBase(att.path).ifBlank { att.path }
                            }
                            val isImg = !isSession && !isRole && isImageContextAttachment(att)
                            val imgOrdinal = if (isImg) imageOrdinals.getOrElse(index) { 0 } else 0
                            val isUploadedFile = !isSession && !isRole && !isImg && att.content.isNotBlank()
                            val isFileMention = !isSession && !isRole && !isImg && !isUploadedFile
                            val chipContainerColor = when {
                                isSession -> lerp(colors.composerBg, tokens.statusWorking, 0.12f)
                                isRole -> lerp(colors.composerBg, colors.accent, 0.12f)
                                isImg -> lerp(colors.composerBg, tokens.colleague4, 0.12f)
                                isFileMention -> lerp(colors.composerBg, tokens.colleague2, 0.12f)
                                else -> SkeinTheme.chipBg
                            }
                            val chipBorderColor = when {
                                isSession -> tokens.statusWorking.copy(alpha = 0.35f)
                                isRole -> colors.accent.copy(alpha = 0.35f)
                                isImg -> tokens.colleague4.copy(alpha = 0.35f)
                                isFileMention -> tokens.colleague2.copy(alpha = 0.35f)
                                else -> tokens.hairlineBorder
                            }
                            Surface(
                                shape = RoundedCornerShape(7.dp),
                                color = chipContainerColor,
                                border = BorderStroke(0.5.dp, chipBorderColor),
                            ) {
                                Row(
                                    modifier = Modifier
                                        .heightIn(min = 32.dp)
                                        .padding(start = 8.dp, end = 2.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                                ) {
                                    if (isSession) {
                                        Icon(
                                            imageVector = Icons.Outlined.Forum,
                                            contentDescription = null,
                                            tint = tokens.statusWorking,
                                            modifier = Modifier.size(12.dp),
                                        )
                                    } else if (isRole) {
                                        Icon(
                                            imageVector = Icons.Outlined.Hub,
                                            contentDescription = null,
                                            tint = colors.accent,
                                            modifier = Modifier.size(12.dp),
                                        )
                                    } else if (isImg) {
                                        Icon(
                                            imageVector = Icons.Outlined.Image,
                                            contentDescription = null,
                                            tint = tokens.colleague4,
                                            modifier = Modifier.size(12.dp),
                                        )
                                    } else if (isUploadedFile) {
                                        Icon(
                                            imageVector = Icons.Outlined.AttachFile,
                                            contentDescription = null,
                                            tint = colors.textMuted,
                                            modifier = Modifier.size(12.dp),
                                        )
                                    } else if (isMentionDirPath(att.path)) {
                                        Icon(
                                            imageVector = Icons.Outlined.Folder,
                                            contentDescription = null,
                                            tint = tokens.colleague2,
                                            modifier = Modifier.size(12.dp),
                                        )
                                    } else {
                                        Icon(
                                            imageVector = Icons.Outlined.Description,
                                            contentDescription = null,
                                            tint = tokens.colleague2,
                                            modifier = Modifier.size(12.dp),
                                        )
                                    }
                                    val lineTag = when {
                                        !isSession && !isRole && att.startLine > 0 && att.endLine > att.startLine ->
                                            ":${att.startLine}-${att.endLine}"
                                        !isSession && !isRole && att.startLine > 0 -> ":${att.startLine}"
                                        else -> ""
                                    }
                                    val extUpper = if (!isSession && !isRole && (isImg || isUploadedFile)) {
                                        fileExtensionLower(base).uppercase()
                                    } else {
                                        ""
                                    }
                                    val approxBytes = if (!isSession && !isRole && att.content.isNotBlank()) {
                                        val rawLen = att.content.substringAfter("base64,", att.content).length.toLong()
                                        if (att.content.contains(";base64,")) (rawLen * 3L) / 4L else rawLen
                                    } else {
                                        0L
                                    }
                                    if (isImg && imgOrdinal > 0) {
                                        Text(
                                            text = "#$imgOrdinal",
                                            color = tokens.colleague4,
                                            style = SkeinTypographyTokens.monoSmall.copy(
                                                fontSize = 10.sp,
                                                fontWeight = FontWeight.Bold,
                                            ),
                                            maxLines = 1,
                                            softWrap = false,
                                        )
                                    }
                                    if (extUpper.isNotEmpty()) {
                                        Text(
                                            text = extUpper,
                                            color = if (isImg) colors.textMuted else colors.activeControlTint,
                                            style = SkeinTypographyTokens.monoSmall.copy(
                                                fontSize = 9.5.sp,
                                                fontWeight = FontWeight.Bold,
                                            ),
                                            maxLines = 1,
                                            softWrap = false,
                                        )
                                    }
                                    Text(
                                        text = when {
                                            isSession || isRole -> "@$base"
                                            isImg || isUploadedFile -> if (approxBytes > 0L) {
                                                "$base (${formatFileSizeBytes(approxBytes)})"
                                            } else {
                                                base
                                            }
                                            else -> "@$base$lineTag"
                                        },
                                        color = when {
                                            isSession -> tokens.statusWorking
                                            isRole -> colors.accent
                                            isFileMention -> tokens.colleague2
                                            else -> colors.text
                                        },
                                        style = when {
                                            isSession -> MaterialTheme.typography.labelSmall.copy(
                                                fontSize = 11.sp,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                            isRole -> SkeinTypographyTokens.monoSmall.copy(
                                                fontSize = 11.sp,
                                                fontWeight = FontWeight.SemiBold,
                                            )
                                            isFileMention -> SkeinTypographyTokens.monoSmall.copy(
                                                fontSize = 11.sp,
                                                fontWeight = FontWeight.Medium,
                                            )
                                            else -> SkeinTypographyTokens.monoSmall.copy(fontSize = 11.sp)
                                        },
                                        maxLines = 1,
                                        softWrap = false,
                                        overflow = TextOverflow.Ellipsis,
                                    )
                                    Box(
                                        modifier = Modifier
                                            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                            .clip(CircleShape)
                                            .clickable(role = Role.Button) { onRemoveAttachment(att) },
                                        contentAlignment = Alignment.Center,
                                    ) {
                                        Icon(
                                            imageVector = Icons.Outlined.Close,
                                            contentDescription = skeinString(SkeinStr.common_remove),
                                            tint = colors.textMuted,
                                            modifier = Modifier.size(13.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                AnimatedVisibility(
                    visible = presentation.showAutoSteerHint && hasPayload && !isSubmittingDraft,
                    enter = SkeinMotion.expandEnter(reducedMotion),
                    exit = SkeinMotion.collapseExit(reducedMotion),
                ) {
                    Text(
                        text = skeinString(SkeinStr.queue_tray_auto_steer_hint),
                        color = colors.textMuted,
                        style = SkeinChatTypography.metaMono,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(start = 14.dp, end = 14.dp, top = 8.dp),
                    )
                }

                // Native composer input (16.sp / 22.sp, bundled Geist typeface with OS CJK fallback)
                // Uses BasicTextField(state = ...) so Android contentReceiver (IME clipboard
                // images, long-press paste, drag-and-drop) and hardware keyboard Ctrl/Cmd+V work directly.
                val inputTextStyle = SkeinTheme.chatStyle(SkeinChatTypography.composerInput)

                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 40.dp)
                        .padding(start = 14.dp, end = 14.dp, top = 10.dp, bottom = 4.dp),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (textFieldState.text.isEmpty()) {
                        Text(
                            text = placeholder,
                            color = colors.textMuted,
                            style = inputTextStyle,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                    }
                    val composerSurfaceBg = SkeinTheme.composerBg
                    val mentionOutputTransformation = remember {
                        StableMentionHighlightOutputTransformation()
                    }
                    SideEffect {
                        mentionOutputTransformation.update(
                            lookup = mentionLookup,
                            sessionColor = tokens.statusWorking,
                            roleColor = colors.accent,
                            fileColor = tokens.colleague2,
                            imageColor = tokens.colleague4,
                            surfaceBg = composerSurfaceBg,
                        )
                    }
                    BasicTextField(
                        state = textFieldState,
                        enabled = !isSubmittingDraft,
                        modifier = Modifier
                            .fillMaxWidth()
                            .focusRequester(inputFocusRequester)
                            .onPreviewKeyEvent { keyEvent ->
                                if (keyEvent.type != KeyEventType.KeyDown) {
                                    return@onPreviewKeyEvent false
                                }
                                val noMods = !keyEvent.isShiftPressed &&
                                    !keyEvent.isCtrlPressed &&
                                    !keyEvent.isAltPressed &&
                                    !keyEvent.isMetaPressed
                                if (!noMods) {
                                    return@onPreviewKeyEvent false
                                }
                                when (keyEvent.key) {
                                    Key.DirectionUp -> {
                                        if (textFieldState.composition != null || isProgrammaticEditing) {
                                            return@onPreviewKeyEvent false
                                        }
                                        val recalled = currentOnStepPromptHistoryUp(
                                            textFieldState.text.toString(),
                                            textFieldState.selection,
                                        )
                                        if (recalled != null) {
                                            val end = TextRange(recalled.length)
                                            isProgrammaticEditing = true
                                            try {
                                                textFieldState.edit {
                                                    replace(0, length, recalled)
                                                    selection = end
                                                }
                                            } finally {
                                                isProgrammaticEditing = false
                                            }
                                            true
                                        } else {
                                            false
                                        }
                                    }
                                    Key.DirectionDown -> {
                                        if (textFieldState.composition != null || isProgrammaticEditing) {
                                            return@onPreviewKeyEvent false
                                        }
                                        val recalled = currentOnStepPromptHistoryDown(
                                            textFieldState.text.toString(),
                                            textFieldState.selection,
                                        )
                                        if (recalled != null) {
                                            val end = TextRange(recalled.length)
                                            isProgrammaticEditing = true
                                            try {
                                                textFieldState.edit {
                                                    replace(0, length, recalled)
                                                    selection = end
                                                }
                                            } finally {
                                                isProgrammaticEditing = false
                                            }
                                            true
                                        } else {
                                            false
                                        }
                                    }
                                    Key.DirectionLeft,
                                    Key.DirectionRight,
                                    Key.MoveHome,
                                    Key.MoveEnd,
                                    Key.PageUp,
                                    Key.PageDown,
                                    -> {
                                        currentOnPromptHistoryCursorMoved()
                                        false
                                    }
                                    else -> false
                                }
                            }
                            .onFocusChanged { focusState ->
                                val wasFocused = inputFocused
                                inputFocused = focusState.isFocused
                                if (focusState.isFocused) {
                                    hadFocusSinceExpand = true
                                } else if (wasFocused) {
                                    currentOnInputFocusLost()
                                }
                            }
                            .platformImagePasteReceiver(
                                onPasteAttachments = onPasteAttachments,
                                onError = onAttachmentError,
                            ),
                        lineLimits = TextFieldLineLimits.MultiLine(maxHeightInLines = 6),
                        textStyle = inputTextStyle.copy(color = colors.text),
                        cursorBrush = SolidColor(focusAccent),
                        outputTransformation = mentionOutputTransformation,
                    )
                }

                // Compact Bottom Controls Row: [28.dp +] + [Model/Effort (+ optional Steer/Queue)] + [30.dp Send/Stop]
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(start = 6.dp, end = 6.dp, bottom = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    // Left 28.dp "+" button opening ComposerAttachSheet in BOTH active & draft modes
                    SkeinTonalCircleButton(
                        icon = Icons.Outlined.Add,
                        contentDescription = skeinString(SkeinStr.composer_attach_sheet_title),
                        onClick = onOpenAttachSheet,
                        size = 28.dp,
                        iconSize = 18.dp,
                        containerColor = Color.Transparent,
                        contentColor = colors.textMuted,
                    )

                    // Horizontal scrolling minimal controls with right-edge DstIn fade mask
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .graphicsLayer { compositingStrategy = CompositingStrategy.Offscreen }
                            .drawWithContent {
                                drawContent()
                                val fade = 18.dp.toPx().coerceAtMost(size.width * 0.35f)
                                if (fade > 0f) {
                                    drawRect(
                                        brush = Brush.horizontalGradient(
                                            colors = listOf(maskColor, Color.Transparent),
                                            startX = size.width - fade,
                                            endX = size.width,
                                        ),
                                        topLeft = Offset(size.width - fade, 0f),
                                        blendMode = BlendMode.DstIn,
                                    )
                                }
                            }
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        if (isRunning && !isDraftMode) {
                            val deliveryLabel = when {
                                effectiveInterruptMode -> skeinString(SkeinStr.composer_action_interrupt_send)
                                effectiveQueueMode -> skeinString(SkeinStr.composer_action_queue)
                                else -> skeinString(SkeinStr.timeline_action_steer)
                            }
                            val chipHighlight = if (colors.isDark) colors.accent else colors.text
                            val isActiveInterject = !effectiveQueueMode
                            val chipTint by animateColorAsState(
                                targetValue = if (isActiveInterject) colors.statusSteer else chipHighlight,
                                animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
                                label = "composer-delivery-tint",
                            )
                            val chipContainerColor by animateColorAsState(
                                targetValue = if (isActiveInterject) {
                                    lerp(SkeinTheme.chipBg, colors.statusSteer, 0.14f)
                                } else {
                                    tokens.secondaryBtnBg
                                },
                                animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
                                label = "composer-delivery-bg",
                            )
                            SkeinContextChip(
                                label = deliveryLabel,
                                leadingGlyph = null,
                                leadingIcon = if (effectiveQueueMode) {
                                    Icons.AutoMirrored.Outlined.PlaylistAdd
                                } else {
                                    Icons.Outlined.ArrowUpward
                                },
                                tint = chipTint,
                                containerColor = chipContainerColor,
                                onClick = {
                                    if (canToggleDelivery) {
                                        useAlternateDelivery = !useAlternateDelivery
                                    }
                                },
                            )
                        }
                        Box(
                            modifier = Modifier
                                .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
                                .clip(CircleShape)
                                .clickable(role = Role.Button, onClick = onOpenModelSheet),
                            contentAlignment = Alignment.Center,
                        ) {
                            Row(
                                modifier = Modifier
                                    .heightIn(min = 24.dp)
                                    .padding(horizontal = 7.dp, vertical = 2.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(4.dp),
                            ) {
                                BrandLogo(
                                    brand = resolveModelBrand(
                                        modelId = modelLabel,
                                        displayName = modelLabel,
                                        provider = "",
                                        harness = harness,
                                    ),
                                    size = 12.dp,
                                )
                                Text(
                                    text = modelChipLabel,
                                    color = colors.text,
                                    style = MaterialTheme.typography.labelSmall.copy(
                                        fontSize = 11.5.sp,
                                        fontWeight = FontWeight.Medium,
                                    ),
                                    maxLines = 1,
                                    softWrap = false,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                        }
                        Spacer(modifier = Modifier.width(10.dp))
                    }

                    // Quiet secondary Stop circle (26.dp visual inside generous 44.dp touch target) while running with draft
                    AnimatedVisibility(
                        visible = isRunning && hasPayload && supportsCancel && !isSubmittingDraft,
                        enter = SkeinMotion.scaleFadeEnter(reducedMotion, initialScale = 0.86f),
                        exit = SkeinMotion.scaleFadeExit(reducedMotion, targetScale = 0.86f),
                    ) {
                        val stopDesc = skeinString(SkeinStr.timeline_action_stop)
                        val secStopInteraction = remember { MutableInteractionSource() }
                        Box(
                            modifier = Modifier
                                .size(44.dp)
                                .clickable(
                                    interactionSource = secStopInteraction,
                                    indication = null,
                                    role = Role.Button,
                                    onClick = onStopTurn,
                                )
                                .semantics { contentDescription = stopDesc },
                            contentAlignment = Alignment.Center,
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(26.dp)
                                    .skeinPressScale(secStopInteraction, pressedScale = 0.92f)
                                    .clip(CircleShape)
                                    .background(tokens.secondaryBtnBg),
                                contentAlignment = Alignment.Center,
                            ) {
                                Box(
                                    modifier = Modifier
                                        .size(9.dp)
                                        .clip(RoundedCornerShape(2.dp))
                                        .background(colors.text),
                                )
                            }
                        }
                    }

                    // Animated Circular Action Button (32.dp visual inside 44.dp accessible touch target)
                    val actionInteraction = remember { MutableInteractionSource() }
                    val actionEnabled = when (buttonVisual) {
                        ComposerButtonVisual.STARTING -> false
                        ComposerButtonVisual.STOP -> supportsCancel
                        ComposerButtonVisual.QUEUE,
                        ComposerButtonVisual.STEER,
                        ComposerButtonVisual.INTERRUPT,
                        ComposerButtonVisual.SEND,
                        -> canSubmitText
                    }
                    val actionDescription = when (buttonVisual) {
                        ComposerButtonVisual.STARTING -> skeinString(SkeinStr.draft_starting_session, harnessShortName(harness))
                        ComposerButtonVisual.STOP -> skeinString(SkeinStr.timeline_action_stop)
                        ComposerButtonVisual.QUEUE -> skeinString(SkeinStr.composer_action_queue)
                        ComposerButtonVisual.STEER -> skeinString(SkeinStr.timeline_action_steer)
                        ComposerButtonVisual.INTERRUPT -> skeinString(SkeinStr.composer_action_interrupt_send)
                        ComposerButtonVisual.SEND -> skeinString(SkeinStr.timeline_action_send)
                    }
                    val targetActionBg = when (buttonVisual) {
                        ComposerButtonVisual.STARTING -> tokens.secondaryBtnBg
                        ComposerButtonVisual.INTERRUPT -> colors.statusSteer
                        else -> tokens.primaryBtnBg
                    }
                    val actionBg by animateColorAsState(
                        targetValue = targetActionBg,
                        animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
                        label = "composer-action-bg",
                    )

                    Box(
                        modifier = Modifier
                            .size(44.dp)
                            .clickable(
                                enabled = actionEnabled,
                                interactionSource = actionInteraction,
                                indication = null,
                                role = Role.Button,
                                onClick = {
                                    when (buttonVisual) {
                                        ComposerButtonVisual.STARTING -> Unit
                                        ComposerButtonVisual.STOP -> onStopTurn()
                                        ComposerButtonVisual.QUEUE -> {
                                            focusManager.clearFocus(force = true)
                                            keyboardController?.hide()
                                            onQueueTurn()
                                            useAlternateDelivery = false
                                        }
                                        ComposerButtonVisual.INTERRUPT -> {
                                            focusManager.clearFocus(force = true)
                                            keyboardController?.hide()
                                            onInterruptAndSend()
                                            useAlternateDelivery = false
                                        }
                                        ComposerButtonVisual.STEER, ComposerButtonVisual.SEND -> {
                                            focusManager.clearFocus(force = true)
                                            keyboardController?.hide()
                                            onSendOrSteer()
                                            useAlternateDelivery = false
                                        }
                                    }
                                },
                            )
                            .semantics { contentDescription = actionDescription },
                        contentAlignment = Alignment.Center,
                    ) {
                        val actionAlpha by animateFloatAsState(
                            targetValue = if (actionEnabled || buttonVisual == ComposerButtonVisual.STARTING) 1f else 0.4f,
                            animationSpec = SkeinMotion.microEffectsSpec(reducedMotion),
                            label = "composer-action-alpha",
                        )
                        Box(
                            modifier = Modifier
                                .size(32.dp)
                                .skeinPressScale(actionInteraction, pressedScale = 0.92f)
                                .alpha(actionAlpha)
                                .clip(CircleShape)
                                .background(actionBg)
                                .then(
                                    if (buttonVisual == ComposerButtonVisual.STARTING) {
                                        Modifier.border(0.5.dp, tokens.hairlineBorder, CircleShape)
                                    } else {
                                        Modifier
                                    },
                                ),
                            contentAlignment = Alignment.Center,
                        ) {
                            AnimatedContent(
                                targetState = buttonVisual,
                                transitionSpec = {
                                    SkeinMotion.composerMorphTransition(reducedMotion)
                                },
                                label = "composer-action-btn",
                            ) { state ->
                                when (state) {
                                    ComposerButtonVisual.STARTING -> {
                                        MascotWorkingLoadingIndicator(
                                            size = MascotStartingButtonSize,
                                            contentDescription = null,
                                        )
                                    }
                                    ComposerButtonVisual.STOP -> {
                                        Box(
                                            modifier = Modifier
                                                .size(10.dp)
                                                .clip(RoundedCornerShape(2.5.dp))
                                                .background(tokens.primaryBtnText),
                                        )
                                    }
                                    ComposerButtonVisual.QUEUE -> {
                                        Icon(
                                            imageVector = Icons.AutoMirrored.Outlined.PlaylistAdd,
                                            contentDescription = null,
                                            tint = tokens.primaryBtnText,
                                            modifier = Modifier.size(16.dp),
                                        )
                                    }
                                    ComposerButtonVisual.STEER,
                                    ComposerButtonVisual.INTERRUPT,
                                    ComposerButtonVisual.SEND,
                                    -> {
                                        Icon(
                                            imageVector = Icons.Outlined.ArrowUpward,
                                            contentDescription = null,
                                            tint = tokens.primaryBtnText,
                                            modifier = Modifier.size(16.dp),
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun SkeinContextChip(
    label: String,
    leadingGlyph: String?,
    onClick: () -> Unit,
    leadingIcon: androidx.compose.ui.graphics.vector.ImageVector? = null,
    leadingContent: (@Composable () -> Unit)? = null,
    tint: Color = SkeinTheme.colors.textMuted,
    containerColor: Color = SkeinTheme.chipBg,
) {
    Box(
        modifier = Modifier
            .defaultMinSize(minWidth = 44.dp, minHeight = 44.dp)
            .clip(CircleShape)
            .clickable(role = Role.Button, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) {
        Surface(
            shape = CircleShape,
            color = containerColor,
            contentColor = tint,
        ) {
            Row(
                modifier = Modifier
                    .heightIn(min = 26.dp)
                    .padding(horizontal = 8.dp, vertical = 3.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                if (leadingContent != null) {
                    leadingContent()
                } else if (leadingIcon != null) {
                    Icon(
                        imageVector = leadingIcon,
                        contentDescription = null,
                        modifier = Modifier.size(12.dp),
                    )
                } else if (!leadingGlyph.isNullOrBlank()) {
                    Text(
                        text = leadingGlyph,
                        style = MaterialTheme.typography.labelSmall.copy(fontSize = 11.5.sp),
                        maxLines = 1,
                        softWrap = false,
                    )
                }
                Text(
                    text = label,
                    style = MaterialTheme.typography.labelSmall.copy(
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.Medium,
                    ),
                    maxLines = 1,
                    softWrap = false,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

private fun timelineItemMatchesQuery(
    item: TimelineDisplayItem,
    query: String,
    isGitProject: Boolean = true,
): Boolean =
    when (item) {
        is TimelineDisplayItem.UserTurnItem -> item.message.content.contains(query, ignoreCase = true)
        is TimelineDisplayItem.SystemMessageItem -> item.message.content.contains(query, ignoreCase = true)
        is TimelineDisplayItem.AssistantTurnBlock -> {
            item.message?.content?.contains(query, ignoreCase = true) == true ||
                item.thoughts.any { it.content.contains(query, ignoreCase = true) } ||
                item.toolCalls.any { it.name.contains(query, ignoreCase = true) || it.output.contains(query, ignoreCase = true) } ||
                item.pinnedSubagents.any { it.title.contains(query, ignoreCase = true) } ||
                item.regularWorkLogs.any { it.title.contains(query, ignoreCase = true) } ||
                item.activitySummary.items.any { act ->
                    act.title.contains(query, ignoreCase = true) ||
                        act.command.contains(query, ignoreCase = true) ||
                        act.summary.contains(query, ignoreCase = true) ||
                        act.output.contains(query, ignoreCase = true) ||
                        act.filePaths.any { it.contains(query, ignoreCase = true) }
                }
        }
        is TimelineDisplayItem.PeerMessageItem -> {
            item.peerMessage.body.contains(query, ignoreCase = true) ||
                item.peerMessage.fromTitle.contains(query, ignoreCase = true) ||
                item.peerMessage.toTitle.contains(query, ignoreCase = true) ||
                (isGitProject && item.peerMessage.fromBranch.contains(query, ignoreCase = true)) ||
                item.replyToSender.contains(query, ignoreCase = true) ||
                item.replyToPreview.contains(query, ignoreCase = true) ||
                item.peerMessage.artifacts.any { it.contains(query, ignoreCase = true) }
        }
        is TimelineDisplayItem.OptimisticTurnItem -> item.optimistic.text.contains(query, ignoreCase = true)
        is TimelineDisplayItem.SessionErrorItem -> item.payload.error.message.contains(query, ignoreCase = true)
    }

// -----------------------------------------------------------------------------
// Legacy Compatible ThreadTimelineScreen (Retained for Existing Callers & Previews)
// -----------------------------------------------------------------------------

@Composable
fun ThreadTimelineScreen(
    session: Session?,
    timeline: SessionTimeline?,
    pendingApprovals: List<ApprovalRequest>,
    isHostSyncing: Boolean,
    syncProgressLabel: String,
    hostLabel: String,
    onBack: () -> Unit,
    onSendOrSteer: (String) -> Unit,
    onCancelTurn: () -> Unit,
    onRetryOptimistic: (String) -> Unit,
    onDismissOptimistic: (String) -> Unit,
    onRespondApproval: (ApprovalRequest, String) -> Unit,
    modifier: Modifier = Modifier,
    onQueueTurn: (String) -> Unit = onSendOrSteer,
    onPromoteQueuedTurn: (String) -> Unit = {},
    onDequeueTurn: (String) -> Unit = {},
    isGitProject: Boolean = true,
) {
    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val focusManager = LocalFocusManager.current
    val keyboardController = LocalSoftwareKeyboardController.current
    val reducedMotion = rememberReducedMotion()
    val density = LocalDensity.current
    val uriHandler = LocalUriHandler.current
    val sessionKey = session?.id.orEmpty()
    var inspectedFileLink by remember(sessionKey) { mutableStateOf<ParsedFileLink?>(null) }
    val legacyAnchorJumpRef = remember(sessionKey) { mutableStateOf<((String, Int) -> Unit)?>(null) }
    val onLegacyMarkdownLinkClick: (MarkdownLinkTarget) -> Unit = remember(uriHandler, sessionKey, legacyAnchorJumpRef) {
        { target ->
            when (target) {
                is MarkdownLinkTarget.WebUrl -> runCatching { uriHandler.openUri(target.url) }
                is MarkdownLinkTarget.DeepLink -> Unit
                is MarkdownLinkTarget.FileLink -> inspectedFileLink = target.file
                is MarkdownLinkTarget.AnchorLink -> legacyAnchorJumpRef.value?.invoke(target.slug, -1)
            }
        }
    }
    val expandedThoughts = remember(sessionKey) { mutableStateMapOf<String, Boolean>() }
    val expandedTools = remember(sessionKey) { mutableStateMapOf<String, Boolean>() }
    val expandedActivityItems = remember(sessionKey) { mutableStateMapOf<String, Boolean>() }
    var draftValue by rememberSaveable(
        sessionKey,
        stateSaver = boundedTextFieldValueSaver(),
    ) { mutableStateOf(TextFieldValue("")) }
    var dockHeight by remember(sessionKey) { mutableStateOf(132.dp) }
    val listState = key(sessionKey) { rememberLazyListState() }
    val chatCanvasBg = if (colors.isDark) colors.background else colors.surface
    val scrolled by remember(listState) {
        derivedStateOf { listState.firstVisibleItemIndex > 0 || listState.firstVisibleItemScrollOffset > 4 }
    }
    val headerBg by animateColorAsState(
        targetValue = if (scrolled) colors.headerBg else chatCanvasBg,
        animationSpec = SkeinMotion.defaultEffectsSpec(reducedMotion),
        label = "legacy-header-bg",
    )

    val subtitle = listOfNotNull(
        hostLabel.takeIf { it.isNotBlank() },
        session?.harness?.takeIf { it.isNotBlank() },
        session?.worktreeId?.takeIf { isGitProject && it.isNotBlank() },
    ).joinToString(" · ")

    val isRunning = isSessionEffectivelyRunning(session, timeline)
    val isTurnActive = isRunning || session?.status == ProtocolConstants.SESSION_WAITING_APPROVAL
    val queuedTurns = timeline?.queuedTurns.orEmpty()
    val legacyPeerFallback = skeinString(SkeinStr.peer_sender_fallback)
    val items = remember(timeline, session, isRunning, legacyPeerFallback, isGitProject) {
        if (timeline == null) emptyList()
        else buildInterleavedTimelineItems(
            timeline = timeline,
            sessionHarness = session?.harness.orEmpty(),
            isSessionRunning = isRunning,
            sessions = listOfNotNull(session),
            peerFallbackLabel = legacyPeerFallback,
            isGitProject = isGitProject,
        )
    }
    var legacyWarmGen by remember(sessionKey) { mutableIntStateOf(0) }
    var legacyStreamingSegments by remember(sessionKey) {
        mutableStateOf<Map<StreamingMarkdownSegmentKey, MarkdownSegmentedDocument>>(emptyMap())
    }
    val legacyWarmSignature = remember(items, legacyStreamingSegments) {
        timelineMarkdownWarmSignature(items, hasImageLoader = false, legacyStreamingSegments)
    }
    val legacyVirtualized = remember(items, legacyWarmGen, legacyStreamingSegments) {
        buildVirtualizedTimelineProjection(
            items = items,
            hasImageLoader = false,
            streamingSegments = legacyStreamingSegments,
        )
    }
    LaunchedEffect(legacyWarmSignature) {
        if (legacyWarmSignature.isEmpty()) return@LaunchedEffect
        val snapshot = items
        val wanted = legacyWarmSignature.toSet()
        val produced = withContext(Dispatchers.Default) {
            val streamingOut = LinkedHashMap<StreamingMarkdownSegmentKey, MarkdownSegmentedDocument>()
            for (item in snapshot) {
                if (!coroutineContext.isActive) break
                val block = item as? TimelineDisplayItem.AssistantTurnBlock ?: continue
                val content = block.message?.content.orEmpty()
                if (content.length <= LARGE_MARKDOWN_SLICE_THRESHOLD_CHARS) continue
                val hash = fastStringHash(content)
                if (Triple(block.key, content.length, hash) !in wanted) continue
                val cacheKey = markdownSegmentCacheKeyOf(content, false, false)
                if (!block.isStreaming && markdownSegmentCache.get(cacheKey) != null) continue
                val doc = segmentMarkdownForTimeline(
                    markdown = content,
                    isStreaming = block.isStreaming,
                    showInlineGallery = true,
                    hasImageLoader = false,
                )
                if (!coroutineContext.isActive) break
                if (shouldCacheTimelineMarkdownSegment(block.isStreaming)) {
                    markdownSegmentCache.put(cacheKey, doc)
                } else {
                    streamingOut[StreamingMarkdownSegmentKey(block.key, content.length, hash, false)] = doc
                }
            }
            streamingOut
        }
        if (produced.isNotEmpty()) {
            legacyStreamingSegments = legacyStreamingSegments + produced
        }
        legacyWarmGen++
    }
    val legacyRows = legacyVirtualized.rows
    val latestLegacyVirtualized by rememberUpdatedState(legacyVirtualized)
    val expandedPeerKeys = remember(sessionKey) { mutableStateMapOf<String, Boolean>() }
    val legacyScope = rememberCoroutineScope()
    val legacyPeerMessages = remember(items) {
        items.filterIsInstance<TimelineDisplayItem.PeerMessageItem>().map { it.peerMessage }
    }
    val legacyPeerReplies = remember(sessionKey, legacyPeerMessages, isGitProject) {
        indexPeerRepliesByParentId(sessionKey, legacyPeerMessages, isGitProject = isGitProject)
    }
    val legacyBottomLiveStatus = remember(session, timeline, items, pendingApprovals) {
        TimelineLiveStatusFallback.resolveFromTimeline(
            session = session,
            timeline = timeline,
            items = items,
            pendingApproval = pendingApprovals.firstOrNull(),
        )
    }
    val autoScrollController = rememberTimelineAutoScrollController(
        sessionKey = sessionKey,
        listState = listState,
        items = items,
        queuedCount = queuedTurns.size,
        isRunning = isRunning,
        composerDockHeight = dockHeight,
        reducedMotion = reducedMotion,
        liveStatusPhase = legacyBottomLiveStatus.phase.wireValue,
        liveStatusDetailKey = if (legacyBottomLiveStatus.active) {
            "${legacyBottomLiveStatus.detail}#${legacyBottomLiveStatus.activeCount}"
        } else {
            ""
        },
        lazyRowCount = legacyRows.size,
    )
    val jumpToLegacyAnchor: (String, Int) -> Unit = remember(sessionKey, listState, autoScrollController, legacyScope) {
        { rawSlug, preferredLogicalIdx ->
            val targetRowIdx = resolveLazyRowIndexForAnchorLink(
                rows = latestLegacyVirtualized.rows,
                rawSlug = rawSlug,
                preferredLogicalItemIdx = preferredLogicalIdx,
            )
            if (targetRowIdx >= 0) {
                autoScrollController.disengageAutoFollow()
                legacyScope.launch {
                    listState.animateScrollToItem(targetRowIdx)
                }
            }
        }
    }
    SideEffect {
        legacyAnchorJumpRef.value = jumpToLegacyAnchor
    }
    val jumpToLegacyPeerMessage: (String) -> Unit = remember(
        items,
        expandedPeerKeys,
        listState,
        legacyScope,
        autoScrollController,
    ) {
        { targetId ->
            val tid = targetId.trim()
            val targetIdx = items.indexOfFirst {
                it is TimelineDisplayItem.PeerMessageItem && it.peerMessage.id.trim() == tid
            }
            if (targetIdx >= 0) {
                val targetRowIdx = latestLegacyVirtualized.firstRowIndexForLogicalItem(targetIdx)
                if (targetRowIdx >= 0) {
                    autoScrollController.disengageAutoFollow()
                    expandedPeerKeys[items[targetIdx].key] = true
                    legacyScope.launch {
                        listState.animateScrollToItem(targetRowIdx)
                    }
                }
            }
        }
    }

    Column(
        modifier = modifier
            .fillMaxSize()
            .background(chatCanvasBg),
    ) {
        Surface(color = headerBg, modifier = Modifier.fillMaxWidth()) {
            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .statusBarsPadding()
                        .padding(horizontal = 8.dp, vertical = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    SkeinBackButton(
                        onClick = onBack,
                        contentDescription = skeinString(SkeinStr.nav_back),
                        size = 30.dp,
                        iconSize = 18.dp,
                    )
                    Column(
                        modifier = Modifier.weight(1f),
                        horizontalAlignment = Alignment.CenterHorizontally,
                    ) {
                        Text(
                            text = session?.title?.ifBlank { session.id } ?: skeinString(SkeinStr.sessions_title),
                            color = colors.text,
                            style = MaterialTheme.typography.titleMedium,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                        )
                        if (subtitle.isNotBlank()) {
                            Text(
                                text = subtitle,
                                color = colors.textMuted,
                                style = MaterialTheme.typography.bodySmall,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                    if (session != null && isGitProject) {
                        DiffStatsText(additions = session.additions, deletions = session.deletions)
                    }
                }
                if (scrolled) {
                    HorizontalDivider(
                        thickness = 0.5.dp,
                        color = tokens.hairlineBorder,
                    )
                }
            }
        }

        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth(),
        ) {
            val hasLegacyEmpty = legacyRows.isEmpty() && queuedTurns.isEmpty()
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxSize()
                    .nestedScroll(autoScrollController.nestedScrollConnection),
                contentPadding = PaddingValues(
                    start = 16.dp,
                    end = 16.dp,
                    top = 12.dp,
                    bottom = dockHeight + 24.dp,
                ),
                verticalArrangement = Arrangement.spacedBy(0.dp),
            ) {
                if (hasLegacyEmpty) {
                    item(key = "legacy-empty", contentType = "empty_state") {
                        SkeinEmptyState(
                            icon = Icons.Outlined.Forum,
                            title = skeinString(SkeinStr.timeline_empty),
                            mascot = SkeinMascot.Welcome,
                            mascotHeight = MASCOT_TIMELINE_HEIGHT_DP.dp,
                        )
                    }
                }

                itemsIndexed(
                    items = legacyRows,
                    key = { _, row -> row.key },
                    contentType = { _, row -> row.contentType },
                ) { rowIdx, row ->
                    val logicalIdx = row.logicalItemIndex
                    val item = row.item
                    val rowTopSpacing = when {
                        rowIdx == 0 -> 0.dp
                        row.sliceIndex == 0 -> 16.dp
                        else -> row.topGapDp.dp
                    }
                    val rowLinkClick: (MarkdownLinkTarget) -> Unit = remember(
                        onLegacyMarkdownLinkClick,
                        jumpToLegacyAnchor,
                        logicalIdx,
                    ) {
                        { target ->
                            if (target is MarkdownLinkTarget.AnchorLink) {
                                jumpToLegacyAnchor(target.slug, logicalIdx)
                            } else {
                                onLegacyMarkdownLinkClick(target)
                            }
                        }
                    }
                    Box(
                        modifier = if (rowTopSpacing > 0.dp) {
                            Modifier.fillMaxWidth().padding(top = rowTopSpacing)
                        } else {
                            Modifier.fillMaxWidth()
                        },
                    ) {
                        when (item) {
                            is TimelineDisplayItem.UserTurnItem -> {
                                UserTurnBubbleCard(message = item.message, searchQuery = "")
                            }
                            is TimelineDisplayItem.AssistantTurnBlock -> {
                                val tailGrowthWindowStart = (legacyRows.lastIndex - 2).coerceAtLeast(0)
                                val isTailGrowthRow = rowIdx >= tailGrowthWindowStart
                                var tailRowHeightPx by remember(row.key) { mutableIntStateOf(-1) }
                                val tailGrowthModifier = if (isTailGrowthRow) {
                                    Modifier.onSizeChanged { size ->
                                        val prev = tailRowHeightPx
                                        tailRowHeightPx = size.height
                                        if (prev >= 0 && size.height > prev) {
                                            autoScrollController.onBottomContentHeightIncreased(size.height - prev)
                                        }
                                    }
                                } else {
                                    Modifier
                                }
                                if (row.isMiddleSlice && row.slice != null) {
                                    MarkdownSliceContent(
                                        slice = row.slice,
                                        modifier = tailGrowthModifier.fillMaxWidth(),
                                        onLinkClick = rowLinkClick,
                                        galleryRefs = emptyList(),
                                        isStreaming = false,
                                    )
                                } else if (!row.isFirstSlice && row.isLastSlice && row.slice != null) {
                                    AssistantTurnTailSlice(
                                        block = item,
                                        slice = row.slice,
                                        segmentedDocument = row.segmentedDocument,
                                        modifier = tailGrowthModifier,
                                        onLinkClick = rowLinkClick,
                                        onOpenDiff = {},
                                        isGitProject = isGitProject,
                                    )
                                } else {
                                    val tExp = expandedThoughts[item.key] ?: false
                                    val toolExp = expandedTools[item.key] ?: false
                                    val turnItemExpandedMap = item.activitySummary.items.associate { actItem ->
                                        actItem.id to (expandedActivityItems["${item.key}|${actItem.id}"] ?: false)
                                    }
                                    val prevPeer = items.getOrNull(logicalIdx - 1) as? TimelineDisplayItem.PeerMessageItem
                                    val coupledAbove = prevPeer != null && resolvePeerCoupling(
                                        peerMsgId = prevPeer.peerMessage.id,
                                        woke = prevPeer.wokeTurn,
                                        nextIsAssistant = true,
                                        nextTrigger = item.peerTrigger,
                                        nextDone = !item.isStreaming,
                                    ).coupled
                                    AssistantTurnCard(
                                        block = item,
                                        thoughtExpanded = tExp,
                                        toolsExpanded = toolExp,
                                        expandedActivityItemIds = turnItemExpandedMap,
                                        searchQuery = "",
                                        modifier = tailGrowthModifier,
                                        onLinkClick = rowLinkClick,
                                        sessions = listOfNotNull(session),
                                        coupledAbove = coupledAbove,
                                        coupledAboveKind = if (coupledAbove) prevPeer?.peerMessage?.kind.orEmpty() else "",
                                        onToggleThought = { expandedThoughts[item.key] = !tExp },
                                        onToggleTools = { expandedTools[item.key] = !toolExp },
                                        onToggleActivityItem = { itemId ->
                                            val key = "${item.key}|$itemId"
                                            expandedActivityItems[key] = !(expandedActivityItems[key] ?: false)
                                        },
                                        onInspectActivityItem = { itemId ->
                                            expandedTools[item.key] = true
                                            expandedActivityItems["${item.key}|$itemId"] = true
                                        },
                                        onOpenDiff = {},
                                        slice = row.slice,
                                        segmentedDocument = row.segmentedDocument,
                                        isLastSlice = row.isLastSlice,
                                        isGitProject = isGitProject,
                                    )
                                }
                            }
                            is TimelineDisplayItem.SystemMessageItem -> SystemTurnCard(
                                message = item.message,
                                onLinkClick = rowLinkClick,
                            )
                            is TimelineDisplayItem.PeerMessageItem -> {
                                val nextAssistant = items.getOrNull(logicalIdx + 1) as? TimelineDisplayItem.AssistantTurnBlock
                                val coupling = resolvePeerCoupling(
                                    peerMsgId = item.peerMessage.id,
                                    woke = item.wokeTurn,
                                    nextIsAssistant = nextAssistant != null,
                                    nextTrigger = nextAssistant?.peerTrigger,
                                    nextDone = !(nextAssistant?.isStreaming ?: false),
                                )
                                PeerCard(
                                    message = item.peerMessage,
                                    currentSessionId = session?.id.orEmpty(),
                                    sessions = listOfNotNull(session),
                                    peerPresences = emptyMap(),
                                    onJumpToSession = {},
                                    wokeTurn = item.wokeTurn,
                                    steeredTurn = item.steeredTurn,
                                    replyToSender = item.replyToSender,
                                    replyToSenderSessionId = item.replyToSenderSessionId,
                                    replyToPreview = item.replyToPreview,
                                    onLinkClick = rowLinkClick,
                                    coupledBelow = coupling.coupled,
                                    coupledLive = coupling.live,
                                    expanded = expandedPeerKeys[item.key] ?: false,
                                    onExpandedChange = { expandedPeerKeys[item.key] = it },
                                    allPeerMessages = legacyPeerMessages,
                                    repliesSummary = legacyPeerReplies[item.peerMessage.id.trim()],
                                    onJumpToPeerMessage = jumpToLegacyPeerMessage,
                                    isGitProject = isGitProject,
                                )
                            }
                            is TimelineDisplayItem.OptimisticTurnItem -> {
                                OptimisticBubbleCard(
                                    message = item.optimistic,
                                    onRetry = { onRetryOptimistic(item.optimistic.clientMsgId) },
                                    onDismiss = { onDismissOptimistic(item.optimistic.clientMsgId) },
                                )
                            }
                            is TimelineDisplayItem.SessionErrorItem -> {
                                SessionErrorTrayCard(payload = item.payload)
                            }
                        }
                    }
                }

                if (legacyRows.isNotEmpty() || legacyBottomLiveStatus.active) {
                    val anchorTop = if (hasLegacyEmpty || legacyRows.isNotEmpty()) 16.dp else 0.dp
                    item(
                        key = TIMELINE_BOTTOM_ANCHOR_KEY,
                        contentType = "bottom_anchor",
                    ) {
                        Box(
                            modifier = if (anchorTop > 0.dp) {
                                Modifier.fillMaxWidth().padding(top = anchorTop)
                            } else {
                                Modifier.fillMaxWidth()
                            },
                        ) {
                            Spacer(modifier = Modifier.height(1.dp))
                            TimelineLiveStatusBar(
                                status = legacyBottomLiveStatus,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(top = 2.dp, bottom = 4.dp)
                                    .defaultMinSize(minHeight = 20.dp),
                            )
                        }
                    }
                }
            }

            val pending = pendingApprovals.firstOrNull()
            if (pending != null || queuedTurns.isNotEmpty() || session != null) {
                SkeinBottomGradientScrim(
                    height = dockHeight,
                    fadeHeight = 44.dp,
                    color = chatCanvasBg,
                )

                Column(
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .onSizeChanged { dockHeight = with(density) { it.height.toDp() } }
                        .imePadding()
                        .navigationBarsPadding()
                        .padding(bottom = 8.dp),
                ) {
                    if (pending != null || queuedTurns.isNotEmpty()) {
                        TelescopingTraysStack(
                            planSteps = emptyList(),
                            queuedTurns = queuedTurns,
                            lastError = null,
                            pendingApproval = pending,
                            pendingApprovalCount = pendingApprovals.size,
                            approvalBoundary = pending?.boundary?.ifBlank { ProtocolConstants.BOUNDARY_COMMAND }.orEmpty(),
                            isHostSyncing = isHostSyncing,
                            syncProgressLabel = syncProgressLabel,
                            canSteer = session?.capabilities?.canSteer == true,
                            isRunning = isTurnActive,
                            supportsCancel = session?.capabilities?.supportsCancel == true,
                            onOpenPlanTab = {},
                            onPromoteQueuedTurn = onPromoteQueuedTurn,
                            onDequeueTurn = onDequeueTurn,
                            onApproveOnce = { onRespondApproval(it, ProtocolConstants.DECISION_APPROVE_ONCE) },
                            onApproveSession = { onRespondApproval(it, ProtocolConstants.DECISION_APPROVE_SESSION) },
                            onDenyApproval = { onRespondApproval(it, ProtocolConstants.DECISION_DENY) },
                            isGitProject = isGitProject,
                        )
                    }

                    if (session != null) {
                        var legacyComposerExpanded by remember(session.id) { mutableStateOf(false) }
                        var legacyExternalEditSeq by remember(session.id) { mutableLongStateOf(0L) }
                        val legacyContextUsage = remember(session, timeline, isTurnActive) {
                            ContextWindowFallback.computeSessionContextUsage(
                                harness = session.harness,
                                modelId = session.model,
                                harnesses = emptyList(),
                                timeline = timeline,
                                isRunning = isTurnActive,
                            )
                        }
                        ExplicitFourVerbComposer(
                            value = draftValue,
                            externalEditSeq = legacyExternalEditSeq,
                            attachments = emptyList(),
                            attachmentError = null,
                            hostName = hostLabel,
                            hostPhase = ProtocolConstants.PHASE_LIVE,
                            isRunning = isTurnActive,
                            canSteer = session.capabilities.canSteer,
                            supportsCancel = session.capabilities.supportsCancel,
                            isSubmittingDraft = false,
                            isDraftMode = false,
                            baseAccessMode = session.accessMode.ifBlank { ProtocolConstants.ACCESS_FULL_AUTO },
                            isPlanMode = session.accessMode == ProtocolConstants.ACCESS_PLAN,
                            isGitProject = isGitProject,
                            branchLabel = if (isGitProject) session.worktreeId.ifBlank { "main" } else "",
                            isNewWorktreeDraft = false,
                            harness = session.harness,
                            modelLabel = session.model,
                            effort = session.reasoningEffort,
                            contextUsage = legacyContextUsage,
                            composerExpanded = legacyComposerExpanded,
                            onComposerExpandedChange = { legacyComposerExpanded = it },
                            onValueChange = { draftValue = it },
                            onRemoveAttachment = {},
                            onDismissAttachmentError = {},
                            onOpenAttachSheet = {},
                            onSendOrSteer = {
                                val toSend = draftValue.text.trim()
                                if (toSend.isNotEmpty()) {
                                    focusManager.clearFocus(force = true)
                                    keyboardController?.hide()
                                    autoScrollController.onUserMessageSubmitted()
                                    if (isTurnActive && !session.capabilities.canSteer) {
                                        onQueueTurn(toSend)
                                    } else {
                                        onSendOrSteer(toSend)
                                    }
                                    draftValue = TextFieldValue("")
                                    legacyExternalEditSeq++
                                    legacyComposerExpanded = false
                                }
                            },
                            onQueueTurn = {
                                val toSend = draftValue.text.trim()
                                if (toSend.isNotEmpty()) {
                                    focusManager.clearFocus(force = true)
                                    keyboardController?.hide()
                                    autoScrollController.onUserMessageSubmitted()
                                    onQueueTurn(toSend)
                                    draftValue = TextFieldValue("")
                                    legacyExternalEditSeq++
                                    legacyComposerExpanded = false
                                }
                            },
                            onStopTurn = onCancelTurn,
                            onOpenAccessSheet = {},
                            onOpenWhereSheet = {},
                            onOpenModelSheet = {},
                        )
                    }
                }
            }
        }
    }

    inspectedFileLink?.let { inspected ->
        FileLinkActionSheet(
            file = inspected,
            canAttachToComposer = false,
            alreadyAttached = false,
            onOpenInDiff = {},
            onAttachToComposer = {},
            onDismiss = { inspectedFileLink = null },
            allowOpenInDiff = isGitProject,
        )
    }
}

@Preview
@Composable
private fun ThreadTimelineScreenPreview() {
    val state = remember { DemoPreviewBridgeClient().state }.collectAsState().value
    val snap = state.snapshot
    val sid = "sess-ssh-pinning"
    SkeinThemeProvider(themeId = SkeinThemeId.SKEIN_DARK) {
        ThreadTimelineScreen(
            session = snap.sessions[sid],
            timeline = snap.timelines[sid],
            pendingApprovals = snap.approvals[sid].orEmpty(),
            isHostSyncing = false,
            syncProgressLabel = "",
            hostLabel = "devbox",
            onBack = {},
            onSendOrSteer = {},
            onCancelTurn = {},
            onRetryOptimistic = {},
            onDismissOptimistic = {},
            onRespondApproval = { _, _ -> },
        )
    }
}
