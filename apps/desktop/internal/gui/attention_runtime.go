package gui

import (
	"sort"
	"strings"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

// pendingApprovalItem holds one projected cross-host approval or structured
// question entry from StateSnapshot.AllApprovals() (ordered ascending by CreatedAt).
type pendingApprovalItem struct {
	Request       protocol.ApprovalRequest
	SessionID     string
	SessionTitle  string
	ProjectID     string
	ProjectName   string
	HostID        string
	WorkspaceRoot string
	Boundary      protocol.ApprovalBoundary
	CreatedAt     time.Time
}

func (app *App) isWindowFocused() bool {
	if app == nil {
		return false
	}
	if w := app.win.Load(); w != nil {
		return app.windowFocused.Load() && w.IsFocused()
	}
	return !app.headlessWindowBlurred
}

func (app *App) autoSummonPeekEnabled() bool {
	return app != nil && app.autoSummonPeek
}

func (app *App) doneInSightQuietEnabled() bool {
	return app != nil && app.doneInSightQuiet
}

func (app *App) escalationEnabledFlag() bool {
	return app != nil && app.escalationEnabled
}

func (app *App) chattyMutePromptEnabled() bool {
	return app != nil && app.chattyMutePrompt
}

// AutoSummonPeekEnabled reports whether automatic approval Peek summon is enabled.
func (app *App) AutoSummonPeekEnabled() bool { return app.autoSummonPeekEnabled() }

// DoneInSightQuietEnabled reports whether quiet done-in-sight suppression is enabled.
func (app *App) DoneInSightQuietEnabled() bool { return app.doneInSightQuietEnabled() }

// EscalationEnabled reports whether waiting-approval 30s/120s escalation is enabled.
func (app *App) EscalationEnabled() bool { return app.escalationEnabledFlag() }

// ChattyMutePromptEnabled reports whether chatty background session mute suggestions are enabled.
func (app *App) ChattyMutePromptEnabled() bool { return app.chattyMutePromptEnabled() }

// PendingApprovalCount returns the total number of pending approvals/questions across all hosts.
func (app *App) PendingApprovalCount() int {
	if app == nil {
		return 0
	}
	return len(app.allPendingApprovals)
}

func (app *App) effectiveThreadWaitingSince(th *threadItem) time.Time {
	if app == nil || th == nil {
		return time.Time{}
	}
	if app.sessionWaitingSince != nil {
		if ts, ok := app.sessionWaitingSince[th.ID]; ok && !ts.IsZero() {
			return ts
		}
	}
	var approvals []protocol.ApprovalRequest
	for _, item := range app.allPendingApprovals {
		if item.SessionID == th.ID {
			approvals = append(approvals, item.Request)
		}
	}
	if len(approvals) == 0 && th.PendingApproval != nil {
		approvals = []protocol.ApprovalRequest{*th.PendingApproval}
	}
	return client.EffectiveSessionWaitingSince(
		protocol.Session{
			ID:        th.ID,
			CreatedAt: th.CreatedAt,
			UpdatedAt: th.UpdatedAt,
		},
		approvals,
		app.activeSubagentsForThread(th),
	)
}

func (app *App) effectiveThreadWorkingSince(th *threadItem) time.Time {
	if app == nil || th == nil {
		return time.Time{}
	}
	if app.sessionWorkingSince != nil {
		if ts, ok := app.sessionWorkingSince[th.ID]; ok && !ts.IsZero() {
			return ts
		}
	}
	return client.EffectiveSessionWorkingSince(
		protocol.Session{
			ID:        th.ID,
			CreatedAt: th.CreatedAt,
			UpdatedAt: th.UpdatedAt,
		},
		nil,
		app.activeSubagentsForThread(th),
	)
}

// formatSidebarElapsed formats an active waiting/working duration without "ago"
// (e.g. "<1m", "35s", "4m", "2h", "1d") using Layer 1 ComputeElapsedDurationBucket.
func (app *App) formatSidebarElapsed(ts, now time.Time) string {
	if app == nil || ts.IsZero() {
		return ""
	}
	bucket := client.ComputeElapsedDurationBucket(ts, now)
	m := app.msgs()
	switch bucket.Unit {
	case client.RelativeAgeJustNow:
		return m.ElapsedUnderMinute()
	case client.RelativeAgeSeconds:
		return m.ElapsedSeconds(bucket.Count)
	case client.RelativeAgeMinutes:
		return m.ElapsedMinutes(bucket.Count)
	case client.RelativeAgeHours:
		return m.ElapsedHours(bucket.Count)
	case client.RelativeAgeDays:
		return m.ElapsedDays(bucket.Count)
	default:
		return ""
	}
}

func (app *App) threadWaitingEscalationTier(th *threadItem, now time.Time) client.EscalationTier {
	if app == nil || th == nil || th.Muted || !app.escalationEnabledFlag() {
		return client.EscalationNone
	}
	rollup := app.parentSubagentRollup(th)
	isWaiting := th.PendingApproval != nil || th.Status == protocol.SessionWaitingApproval || rollup.WaitingApproval
	if !isWaiting {
		return client.EscalationNone
	}
	waitingSince := app.effectiveThreadWaitingSince(th)
	if waitingSince.IsZero() {
		return client.EscalationNone
	}
	return client.EvaluateEscalationTier(now.Sub(waitingSince))
}

func (app *App) hasActiveAttentionOrWorkingThread() bool {
	if app == nil {
		return false
	}
	if len(app.allPendingApprovals) > 0 {
		return true
	}
	for _, th := range app.flatThreads {
		if th == nil || th.Archived {
			continue
		}
		if app.isThreadRunning(th) || th.PendingApproval != nil || th.Status == protocol.SessionWaitingApproval {
			return true
		}
		if rollup := app.parentSubagentRollup(th); rollup.Count > 0 || rollup.WaitingApproval {
			return true
		}
	}
	return false
}

func compareTimeAscZeroLast(a, b time.Time) int {
	aZero := a.IsZero()
	bZero := b.IsZero()
	if aZero && bZero {
		return 0
	}
	if aZero {
		return 1
	}
	if bZero {
		return -1
	}
	if a.Before(b) {
		return -1
	}
	if a.After(b) {
		return 1
	}
	return 0
}

func sortThreadsByWaitingSinceAsc(app *App, threads []*threadItem) {
	if len(threads) <= 1 {
		return
	}
	waiting := make(map[string]time.Time, len(threads))
	for _, th := range threads {
		if th == nil {
			continue
		}
		waiting[th.ID] = app.effectiveThreadWaitingSince(th)
	}
	sort.SliceStable(threads, func(i, j int) bool {
		a, b := threads[i], threads[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if cmp := compareTimeAscZeroLast(waiting[a.ID], waiting[b.ID]); cmp != 0 {
			return cmp < 0
		}
		return a.ID < b.ID
	})
}

func sortThreadsByWorkingSinceAsc(app *App, threads []*threadItem) {
	if len(threads) <= 1 {
		return
	}
	working := make(map[string]time.Time, len(threads))
	for _, th := range threads {
		if th == nil {
			continue
		}
		working[th.ID] = app.effectiveThreadWorkingSince(th)
	}
	sort.SliceStable(threads, func(i, j int) bool {
		a, b := threads[i], threads[j]
		if a.Pinned != b.Pinned {
			return a.Pinned
		}
		if cmp := compareTimeAscZeroLast(working[a.ID], working[b.ID]); cmp != 0 {
			return cmp < 0
		}
		return a.ID < b.ID
	})
}

// -----------------------------------------------------------------------------
// 1s Dwell Read-Clear (READ_MS = 1000ms)
// -----------------------------------------------------------------------------

func (app *App) unreadDwellDuration() time.Duration {
	if app != nil && app.unreadDwellOverride > 0 {
		return app.unreadDwellOverride
	}
	return client.AttentionReadDwell
}

// SetUnreadDwellDurationForTest overrides the unread dwell duration in tests.
func (app *App) SetUnreadDwellDurationForTest(d time.Duration) {
	if app == nil {
		return
	}
	app.attentionMu.Lock()
	app.unreadDwellOverride = d
	app.attentionMu.Unlock()
}

func (app *App) cancelUnreadDwellClear() {
	if app == nil {
		return
	}
	app.attentionMu.Lock()
	if app.unreadDwellTimer != nil {
		app.unreadDwellTimer.Stop()
		app.unreadDwellTimer = nil
	}
	app.unreadDwellGen++
	app.unreadDwellThreadID = ""
	app.unreadDwellDeadline = time.Time{}
	app.attentionMu.Unlock()
}

func (app *App) armUnreadDwellClear(th *threadItem) {
	if app == nil {
		return
	}
	app.cancelUnreadDwellClear()
	if th == nil || !th.Unread || th.ID == "" {
		return
	}
	if !app.isViewingThread(th.ID) {
		return
	}
	dwell := app.unreadDwellDuration()
	now := app.now()

	app.attentionMu.Lock()
	app.unreadDwellGen++
	gen := app.unreadDwellGen
	threadID := th.ID
	app.unreadDwellThreadID = threadID
	app.unreadDwellDeadline = now.Add(dwell)
	app.unreadDwellTimer = time.AfterFunc(dwell, func() {
		app.postUI(func() {
			app.fireUnreadDwell(threadID, gen, true)
		})
	})
	app.attentionMu.Unlock()
}

func (app *App) fireUnreadDwell(threadID string, gen uint64, ignoreDeadline bool) bool {
	if app == nil || threadID == "" {
		return false
	}
	now := app.now()
	app.attentionMu.Lock()
	if app.unreadDwellGen != gen || app.unreadDwellThreadID != threadID {
		app.attentionMu.Unlock()
		return false
	}
	if !ignoreDeadline && !app.unreadDwellDeadline.IsZero() && now.Before(app.unreadDwellDeadline) {
		app.attentionMu.Unlock()
		return false
	}
	if app.unreadDwellTimer != nil {
		app.unreadDwellTimer.Stop()
		app.unreadDwellTimer = nil
	}
	app.unreadDwellThreadID = ""
	app.unreadDwellDeadline = time.Time{}
	app.attentionMu.Unlock()

	if !app.isViewingThread(threadID) {
		return false
	}
	th := app.threadByID(threadID)
	if th == nil || !th.Unread {
		return false
	}
	app.setThreadUnread(th, false)
	return true
}

// CheckUnreadDwellAt checks whether an armed unread dwell timer has reached
// its deadline at now, firing it if due and the thread is still in view.
func (app *App) CheckUnreadDwellAt(now time.Time) bool {
	if app == nil {
		return false
	}
	if now.IsZero() {
		now = app.now()
	}
	app.attentionMu.Lock()
	threadID := app.unreadDwellThreadID
	gen := app.unreadDwellGen
	deadline := app.unreadDwellDeadline
	app.attentionMu.Unlock()
	if threadID == "" || deadline.IsZero() || now.Before(deadline) {
		return false
	}
	return app.fireUnreadDwell(threadID, gen, true)
}

// FlushUnreadDwellForTest immediately fires any armed unread dwell timer
// if the armed thread is still actively viewed in a focused window.
func (app *App) FlushUnreadDwellForTest() bool {
	if app == nil {
		return false
	}
	app.attentionMu.Lock()
	threadID := app.unreadDwellThreadID
	gen := app.unreadDwellGen
	app.attentionMu.Unlock()
	if threadID == "" {
		return false
	}
	return app.fireUnreadDwell(threadID, gen, true)
}

// HasPendingUnreadDwell reports whether an unread dwell timer is currently armed.
func (app *App) HasPendingUnreadDwell() bool {
	if app == nil {
		return false
	}
	app.attentionMu.Lock()
	pending := app.unreadDwellThreadID != ""
	app.attentionMu.Unlock()
	return pending
}

// -----------------------------------------------------------------------------
// 1s Typing Quiet Window & Auto-Summon Peek (QUIET_MS = 1000ms)
// -----------------------------------------------------------------------------

func (app *App) recordUserTyping(now time.Time) {
	if app == nil {
		return
	}
	if now.IsZero() {
		now = app.now()
	}
	app.attentionMu.Lock()
	app.lastUserTypingAt = now
	if app.autoSummonPending {
		app.rescheduleAutoSummonLocked(now)
	}
	app.attentionMu.Unlock()
}

// RecordUserTypingForTest records a simulated typing timestamp for quiet-window tests.
func (app *App) RecordUserTypingForTest(now time.Time) {
	app.recordUserTyping(now)
}

// LastUserTypingAt returns the last recorded user typing timestamp.
func (app *App) LastUserTypingAt() time.Time {
	if app == nil {
		return time.Time{}
	}
	app.attentionMu.Lock()
	ts := app.lastUserTypingAt
	app.attentionMu.Unlock()
	return ts
}

func (app *App) cancelAutoSummonTimer() {
	if app == nil {
		return
	}
	app.attentionMu.Lock()
	if app.autoSummonTimer != nil {
		app.autoSummonTimer.Stop()
		app.autoSummonTimer = nil
	}
	app.autoSummonGen++
	app.autoSummonPending = false
	app.autoSummonDeadline = time.Time{}
	app.autoSummonTargetID = ""
	app.attentionMu.Unlock()
}

func (app *App) isBlockingModalForAutoSummon() bool {
	if app == nil {
		return true
	}
	return app.isStrictModalOpen() ||
		app.settingsOpen ||
		app.commandOpen ||
		ensureBool(&app.pickerOpen).Peek() ||
		ensureBool(&app.remoteModalOpen).Peek() ||
		ensureBool(&app.archivedModalOpen).Peek() ||
		ensureBool(&app.usageQuotasDrawerOpen).Peek() ||
		app.hasComposerNonModalPopoverOpen() ||
		app.isFlashActive() ||
		app.keymapEditOpen ||
		app.IsPeekOverlayOpen()
}

func (app *App) rescheduleAutoSummonLocked(now time.Time) {
	if app.autoSummonTimer != nil {
		app.autoSummonTimer.Stop()
		app.autoSummonTimer = nil
	}
	app.autoSummonGen++
	gen := app.autoSummonGen
	deadline := now.Add(client.AttentionQuietWindow)
	if !app.lastUserTypingAt.IsZero() {
		typingEnd := app.lastUserTypingAt.Add(client.AttentionQuietWindow)
		if typingEnd.After(now) {
			deadline = typingEnd
		} else {
			deadline = now
		}
	}
	app.autoSummonDeadline = deadline
	wait := deadline.Sub(now)
	if wait <= 0 {
		wait = time.Millisecond
	}
	app.autoSummonTimer = time.AfterFunc(wait, func() {
		app.postUI(func() {
			app.tryFireAutoSummon(app.now(), gen, false)
		})
	})
}

func (app *App) maybeScheduleAutoSummonForApproval(req protocol.ApprovalRequest, muted bool, now time.Time) {
	if app == nil || muted || req.ApprovalID == "" || !app.autoSummonPeekEnabled() {
		return
	}
	if app.peekDeferredIDs != nil && app.peekDeferredIDs[req.ApprovalID] {
		return
	}
	if app.autoSummonSeenIDs == nil {
		app.autoSummonSeenIDs = make(map[string]bool)
	}
	if app.autoSummonSeenIDs[req.ApprovalID] {
		return
	}
	// Only auto-summon for background sessions (user isn't currently viewing that thread).
	if app.isViewingThread(req.SessionID) {
		app.autoSummonSeenIDs[req.ApprovalID] = true
		return
	}
	app.autoSummonSeenIDs[req.ApprovalID] = true

	if now.IsZero() {
		now = app.now()
	}

	app.attentionMu.Lock()
	lastTyping := app.lastUserTypingAt
	inQuietWindow := !lastTyping.IsZero() && now.Sub(lastTyping) < client.AttentionQuietWindow
	if inQuietWindow {
		app.autoSummonPending = true
		app.autoSummonTargetID = req.ApprovalID
		app.rescheduleAutoSummonLocked(now)
		app.attentionMu.Unlock()
		return
	}
	app.attentionMu.Unlock()

	if app.isBlockingModalForAutoSummon() {
		return
	}
	app.OpenPeekOverlay(req.ApprovalID)
}

func (app *App) tryFireAutoSummon(now time.Time, gen uint64, ignoreGen bool) bool {
	if app == nil {
		return false
	}
	if now.IsZero() {
		now = app.now()
	}
	app.attentionMu.Lock()
	if !app.autoSummonPending {
		app.attentionMu.Unlock()
		return false
	}
	if !ignoreGen && app.autoSummonGen != gen {
		app.attentionMu.Unlock()
		return false
	}
	if !app.lastUserTypingAt.IsZero() && now.Sub(app.lastUserTypingAt) < client.AttentionQuietWindow {
		// User kept typing: extend quiet window until a full 1s of silence.
		app.rescheduleAutoSummonLocked(now)
		app.attentionMu.Unlock()
		return false
	}
	targetID := app.autoSummonTargetID
	if app.autoSummonTimer != nil {
		app.autoSummonTimer.Stop()
		app.autoSummonTimer = nil
	}
	app.autoSummonPending = false
	app.autoSummonDeadline = time.Time{}
	app.autoSummonTargetID = ""
	app.attentionMu.Unlock()

	if !app.autoSummonPeekEnabled() || app.isBlockingModalForAutoSummon() {
		return false
	}
	chosenID := app.pickAutoSummonTarget(targetID)
	if chosenID == "" {
		return false
	}
	app.OpenPeekOverlay(chosenID)
	return true
}

func (app *App) pickAutoSummonTarget(preferredID string) string {
	eligible := func(item pendingApprovalItem) bool {
		if item.Request.ApprovalID == "" {
			return false
		}
		if app.peekDeferredIDs != nil && app.peekDeferredIDs[item.Request.ApprovalID] {
			return false
		}
		if th := app.threadByID(item.SessionID); th != nil && th.Muted {
			return false
		}
		return true
	}
	if preferredID != "" {
		for _, item := range app.allPendingApprovals {
			if item.Request.ApprovalID == preferredID && eligible(item) {
				return preferredID
			}
		}
	}
	for _, item := range app.allPendingApprovals {
		if eligible(item) {
			return item.Request.ApprovalID
		}
	}
	return ""
}

// FlushAutoSummonPeekForTest evaluates any pending quiet-window auto-summon at now.
func (app *App) FlushAutoSummonPeekForTest(now time.Time) bool {
	return app.tryFireAutoSummon(now, 0, true)
}

// HasPendingAutoSummon reports whether an auto-summon timer is waiting for typing silence.
func (app *App) HasPendingAutoSummon() bool {
	if app == nil {
		return false
	}
	app.attentionMu.Lock()
	pending := app.autoSummonPending
	app.attentionMu.Unlock()
	return pending
}

// -----------------------------------------------------------------------------
// Waiting Escalation Ladder (30s Ring / 120s Nudge)
// -----------------------------------------------------------------------------

func (app *App) evaluateApprovalEscalations(now time.Time) bool {
	return app.evaluateApprovalEscalationsWithBaseline(now, false)
}

func (app *App) evaluateApprovalEscalationsWithBaseline(now time.Time, forceBaseline bool) bool {
	if app == nil {
		return false
	}
	if now.IsZero() {
		now = app.now()
	}
	if app.approvalEscalationTier == nil {
		app.approvalEscalationTier = make(map[string]client.EscalationTier)
	}
	if app.approvalNudged == nil {
		app.approvalNudged = make(map[string]bool)
	}

	activeIDs := make(map[string]bool, len(app.allPendingApprovals))
	visualChanged := false
	playNudgeSound := false

	for _, item := range app.allPendingApprovals {
		apprID := item.Request.ApprovalID
		if apprID == "" {
			continue
		}
		th := app.threadByID(item.SessionID)
		if th != nil && th.Muted {
			continue
		}
		activeIDs[apprID] = true

		waitStart := item.CreatedAt
		if waitStart.IsZero() && th != nil {
			waitStart = app.effectiveThreadWaitingSince(th)
		}
		if waitStart.IsZero() {
			continue
		}

		tier := client.EscalationNone
		if app.escalationEnabledFlag() {
			tier = client.EvaluateEscalationTier(now.Sub(waitStart))
		}
		prevTier := app.approvalEscalationTier[apprID]
		if tier != prevTier {
			app.approvalEscalationTier[apprID] = tier
			visualChanged = true
		}

		if tier == client.EscalationNudge && app.escalationEnabledFlag() && !app.approvalNudged[apprID] {
			app.approvalNudged[apprID] = true
			hostID := item.HostID
			if hostID == "" && th != nil {
				hostID = th.HostID
			}
			isBaseline := forceBaseline || !app.isHostHookBaselined(hostID)
			if !isBaseline {
				playNudgeSound = true
				app.notifyDesktopApprovalEscalated(item, waitStart, now)
			}
		}
	}

	if playNudgeSound && app.sound != nil {
		app.sound.Play(SoundCueAttention)
	}

	for id := range app.approvalEscalationTier {
		if !activeIDs[id] {
			delete(app.approvalEscalationTier, id)
			visualChanged = true
		}
	}
	for id := range app.approvalNudged {
		if !activeIDs[id] {
			delete(app.approvalNudged, id)
		}
	}
	for id := range app.autoSummonSeenIDs {
		if !activeIDs[id] {
			delete(app.autoSummonSeenIDs, id)
		}
	}
	return visualChanged
}

func (app *App) notifyDesktopApprovalEscalated(item pendingApprovalItem, waitStart, now time.Time) {
	if app == nil || app.desktopNotifier == nil {
		return
	}
	m := app.msgs()
	label := strings.TrimSpace(item.SessionTitle)
	if label == "" {
		label = strings.TrimSpace(item.SessionID)
	}
	if label == "" {
		label = "Skein"
	}
	elapsed := app.formatSidebarElapsed(waitStart, now)
	waitPrefix := ""
	if elapsed != "" {
		waitPrefix = m.ApprovalWaitingElapsed(elapsed)
	}
	req := item.Request
	isInput := isQuestionApproval(&req) || item.Boundary == protocol.BoundaryQuestion
	if isInput {
		firstQuestion := ""
		if len(req.Questions) > 0 {
			firstQuestion = req.Questions[0].Question
		}
		detail := firstNonEmptyString(
			firstQuestion,
			req.Message,
			req.Title,
			approvalRequestSummary(&req),
			m.NotifyBodyInputFallback(),
		)
		body := detail
		if waitPrefix != "" {
			body = waitPrefix + " · " + detail
		}
		app.desktopNotifier.Notify(DesktopNotification{
			Kind:      DesktopNotifyInput,
			Title:     m.NotifyTitleInput(label),
			Body:      body,
			SessionID: item.SessionID,
			HostID:    item.HostID,
			Boundary:  string(item.Boundary),
		})
		return
	}

	detail := firstNonEmptyString(
		approvalRequestSummary(&req),
		req.Message,
		m.NotifyBodyApprovalFallback(),
	)
	body := detail
	if waitPrefix != "" {
		body = waitPrefix + " · " + detail
	}
	app.desktopNotifier.Notify(DesktopNotification{
		Kind:      DesktopNotifyApproval,
		Title:     m.NotifyTitleApproval(label),
		Body:      body,
		SessionID: item.SessionID,
		HostID:    item.HostID,
		Boundary:  string(item.Boundary),
	})
}

func (app *App) clearSessionAttentionState(sessionID string) {
	if app == nil || sessionID == "" {
		return
	}
	delete(app.chattyPingHistory, sessionID)
	delete(app.chattyOfferSentAt, sessionID)
	for _, item := range app.allPendingApprovals {
		if item.SessionID == sessionID {
			delete(app.approvalEscalationTier, item.Request.ApprovalID)
			delete(app.approvalNudged, item.Request.ApprovalID)
		}
	}
}

// TickAttentionForTest evaluates approval escalation tiers and refreshes sidebar
// age/escalation signals deterministically at now.
func (app *App) TickAttentionForTest(now time.Time) {
	if app == nil {
		return
	}
	if now.IsZero() {
		now = app.now()
	}
	changed := app.evaluateApprovalEscalations(now)
	app.CheckUnreadDwellAt(now)
	app.tryFireAutoSummon(now, 0, true)
	app.notifySidebarAgeTick()
	if changed || app.IsPeekOverlayOpen() {
		app.notifyOverlay()
	}
}

// -----------------------------------------------------------------------------
// Chatty Background Session Mute Offer (>= 3 pings in 5 minutes)
// -----------------------------------------------------------------------------

func (app *App) recordBackgroundAttentionPing(sessID, sessTitle string, muted bool, now time.Time) {
	if app == nil || muted || !app.chattyMutePromptEnabled() {
		return
	}
	sid := strings.TrimSpace(sessID)
	if sid == "" || app.isViewingThread(sid) {
		return
	}
	if now.IsZero() {
		now = app.now()
	}
	if app.chattyPingHistory == nil {
		app.chattyPingHistory = make(map[string][]time.Time)
	}
	if app.chattyOfferSentAt == nil {
		app.chattyOfferSentAt = make(map[string]time.Time)
	}
	pruned, shouldOffer := client.RecordAttentionPing(app.chattyPingHistory[sid], now)
	app.chattyPingHistory[sid] = pruned
	if !shouldOffer {
		return
	}
	if lastOffer, ok := app.chattyOfferSentAt[sid]; ok && !lastOffer.IsZero() && now.Sub(lastOffer) < client.AttentionChattyWindow {
		return
	}
	app.chattyOfferSentAt[sid] = now

	displayTitle := strings.TrimSpace(sessTitle)
	if displayTitle == "" {
		if th := app.threadByID(sid); th != nil && strings.TrimSpace(th.Title) != "" {
			displayTitle = strings.TrimSpace(th.Title)
		} else {
			displayTitle = sid
		}
	}
	m := app.msgs()
	app.showToastSpec(ToastSpec{
		Key:   "chatty-mute-" + sid,
		Title: m.NotifyChattyTitle(displayTitle),
		Body:  m.NotifyChattyBody(),
		Tone:  ToastToneInfo,
		Action: &ToastAction{
			Label: m.NotifyChattyMuteAction(),
			Run: func() {
				if th := app.threadByID(sid); th != nil {
					app.setThreadMuted(th, true)
				}
			},
		},
	})
}
