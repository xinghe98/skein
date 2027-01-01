package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	pushDispatchTimeout           = 10 * time.Second
	planProgressMinPushInterval   = 3 * time.Second
	liveActivityEndDismissalSec   = 300
	liveActivityActivityGroupID   = "skein-live-agent"
	liveActivityAttributesType    = "SkeinAgentActivityAttributes"
	liveActivityTopicSuffix       = ".push-type.liveactivity"
	maxSanitizedLabelRunes        = 40
	maxAPNsCollapseIDBytes        = 64
	androidAlertChannelID         = "skein-agent-alerts"
	androidCompletionChannelID    = "skein-agent-completion"
	defaultLiveActivityThemeID    = "dusk_light"

	liveStatusWaitingApproval = "waiting_approval"
	liveStatusRunning         = "running"
	liveStatusIdle            = "idle"
	liveStatusError           = "error"

	livePhaseRunning         = "running"
	livePhaseWaitingApproval = "waiting_for_approval"
	livePhaseWaitingInput    = "waiting_for_input"
	livePhaseCompleted       = "completed"
	livePhaseFailed          = "failed"
)

// PushDispatcherConfig configures the daemon's non-blocking remote push dispatcher.
type PushDispatcherConfig struct {
	HostID             string
	HostName           string
	Store              *store.Store
	Hub                *EventHub
	Approvals          *ApprovalQueue
	SenderProvider     func() (transport.RelayPushSender, bool)
	DirectAPNSProvider func() (transport.RelayPushSender, bool, string)
	ShutdownCh         <-chan struct{}
	WG                 *sync.WaitGroup
}

type planProgressCount struct {
	done  int
	total int
}

// PushDispatcher listens to EventHub in an isolated background goroutine and
// dispatches sanitized APNs/FCM alert pushes and iOS Live Activity remote pushes
// via direct Apple APNs (when configured) and/or the active E2EE relay host tunnel.
//
// Security invariant:
// Relay nodes and APNs/FCM gateways are untrusted. Push payloads MUST NEVER
// include raw commands, file paths, prompts, assistant output, error messages,
// plan step descriptions, or peer message bodies.
type PushDispatcher struct {
	hostID             string
	hostName           string
	store              *store.Store
	hub                *EventHub
	approvals          *ApprovalQueue
	senderProvider     func() (transport.RelayPushSender, bool)
	directAPNSProvider func() (transport.RelayPushSender, bool, string)
	shutdownCh         <-chan struct{}
	wg                 *sync.WaitGroup

	sub   *Subscription
	unsub func()

	mu                  sync.Mutex
	unsupported         bool
	unsupportedReason   string
	lastLiveFingerprint map[string]string
	liveActivityActive  map[string]bool
	lastPlanPushAt      map[string]time.Time
	planProgress        map[string]planProgressCount
}

// NewPushDispatcher constructs and starts a PushDispatcher subscribed to cfg.Hub.
func NewPushDispatcher(cfg PushDispatcherConfig) *PushDispatcher {
	d := &PushDispatcher{
		hostID:              strings.TrimSpace(cfg.HostID),
		hostName:            sanitizePushContextLabel(cfg.HostName),
		store:               cfg.Store,
		hub:                 cfg.Hub,
		approvals:           cfg.Approvals,
		senderProvider:      cfg.SenderProvider,
		directAPNSProvider:  cfg.DirectAPNSProvider,
		shutdownCh:          cfg.ShutdownCh,
		wg:                  cfg.WG,
		lastLiveFingerprint: make(map[string]string),
		liveActivityActive:  make(map[string]bool),
		lastPlanPushAt:      make(map[string]time.Time),
		planProgress:        make(map[string]planProgressCount),
	}
	if d.hub != nil {
		d.sub, d.unsub = d.hub.Subscribe(nil)
		if d.wg != nil {
			d.wg.Add(1)
		}
		go d.runLoop()
	}
	return d
}

// OnRelayConnected resets cached relay push-unsupported state whenever the
// outbound relay connection (re)establishes.
func (d *PushDispatcher) OnRelayConnected() {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.unsupported = false
	d.unsupportedReason = ""
	d.mu.Unlock()
}

// Status returns the current relay push capability and sanitized device list
// (raw tokens are never exposed).
func (d *PushDispatcher) Status(ctx context.Context) (protocol.PushStatusResult, error) {
	if d == nil || d.store == nil {
		return protocol.PushStatusResult{
			UnsupportedReason: "push_store_unavailable",
		}, nil
	}

	stored, err := d.store.ListPushDevices(ctx)
	if err != nil {
		return protocol.PushStatusResult{}, err
	}

	records := make([]protocol.PushDeviceRecord, 0, len(stored))
	activeCount := 0
	for _, dev := range stored {
		records = append(records, dev.ToProtocolRecord())
		if !dev.Disabled {
			activeCount++
		}
	}

	var (
		relaySender    transport.RelayPushSender
		relayConnected bool
		directSender   transport.RelayPushSender
		directOK       bool
		directErr      string
	)
	if d.senderProvider != nil {
		relaySender, relayConnected = d.senderProvider()
	}
	if d.directAPNSProvider != nil {
		directSender, directOK, directErr = d.directAPNSProvider()
	}

	d.mu.Lock()
	unsupported := d.unsupported
	unsupportedReason := d.unsupportedReason
	d.mu.Unlock()

	directReady := directOK && directSender != nil
	relayReady := relayConnected && relaySender != nil && !unsupported
	pushSupported := directReady || relayReady

	transportLabel := "none"
	switch {
	case directReady && relayReady:
		transportLabel = "direct_apns+relay"
	case directReady:
		transportLabel = "direct_apns"
	case relayReady:
		transportLabel = "relay"
	}

	reason := ""
	if !pushSupported {
		switch {
		case strings.TrimSpace(directErr) != "":
			reason = "apns_config_error"
		case relayConnected && relaySender != nil && unsupported:
			reason = unsupportedReason
			if reason == "" {
				reason = "relay_push_unsupported"
			}
		default:
			reason = "relay_disconnected"
		}
	}

	return protocol.PushStatusResult{
		RelayConnected:       relayConnected && relaySender != nil,
		PushSupported:        pushSupported,
		DirectAPNSConfigured: directReady,
		DirectAPNSError:      strings.TrimSpace(directErr),
		PushTransport:        transportLabel,
		RegisteredDevices:    activeCount,
		UnsupportedReason:    reason,
		Devices:              records,
	}, nil
}

func (d *PushDispatcher) runLoop() {
	defer func() {
		if d.unsub != nil {
			d.unsub()
		}
		if d.wg != nil {
			d.wg.Done()
		}
	}()

	for {
		select {
		case <-d.shutdownCh:
			return
		case env, ok := <-d.sub.Events():
			if !ok {
				return
			}
			d.handleEvent(env)
		}
	}
}

func (d *PushDispatcher) newDispatchContext() (context.Context, context.CancelFunc) {
	baseCtx, cancel := context.WithTimeout(context.Background(), pushDispatchTimeout)
	if d.shutdownCh == nil {
		return baseCtx, cancel
	}
	stop := make(chan struct{})
	go func() {
		select {
		case <-d.shutdownCh:
			cancel()
		case <-stop:
		}
	}()
	return baseCtx, func() {
		close(stop)
		cancel()
	}
}

type outboundPushItem struct {
	deviceID        string
	isLiveActivity  bool
	liveFingerprint string
	liveActive      bool
	notif           transport.RelayPushNotification
}

func (d *PushDispatcher) handleEvent(env protocol.EventEnvelope) {
	if d.store == nil || (d.senderProvider == nil && d.directAPNSProvider == nil) {
		return
	}

	var (
		wantAlert          bool
		alertKind          protocol.PushEventKind
		alertSessionID     string
		alertBoundary      protocol.ApprovalBoundary
		wantLiveUpdate     bool
		liveTerminal       bool
		isPlanProgressOnly bool
		triggerApproval    *protocol.ApprovalRequest
	)

	switch env.Type {
	case protocol.EventApprovalRequested:
		var req protocol.ApprovalRequest
		if err := json.Unmarshal(env.Payload, &req); err != nil {
			return
		}
		if req.AutoApproved {
			return
		}
		var extra struct {
			IsQuestion bool `json:"is_question"`
		}
		_ = json.Unmarshal(env.Payload, &extra)

		sid := strings.TrimSpace(env.SessionID)
		if sid == "" {
			sid = strings.TrimSpace(req.SessionID)
		}
		if sid == "" {
			return
		}
		req.SessionID = sid
		isQuestion := extra.IsQuestion ||
			req.Kind == protocol.ApprovalQuestion ||
			req.Boundary == protocol.BoundaryQuestion ||
			len(req.Questions) > 0
		if isQuestion {
			alertKind = protocol.PushEventInput
			alertBoundary = protocol.BoundaryQuestion
		} else {
			alertKind = protocol.PushEventApproval
			alertBoundary = req.Boundary
			if alertBoundary == "" {
				alertBoundary = protocol.ClassifyApprovalBoundary(req, "")
			}
		}
		alertSessionID = sid
		wantAlert = true
		wantLiveUpdate = true
		triggerApproval = &req

	case protocol.EventTurnCompleted:
		var payload struct {
			protocol.TurnCompletedPayload
			Status    string `json:"status"`
			Cancelled bool   `json:"cancelled"`
		}
		_ = json.Unmarshal(env.Payload, &payload)

		sid := strings.TrimSpace(env.SessionID)
		if sid != "" {
			d.mu.Lock()
			delete(d.planProgress, sid)
			d.mu.Unlock()
		}
		sr := strings.ToLower(strings.TrimSpace(payload.StopReason))
		st := strings.ToLower(strings.TrimSpace(payload.Status))
		isCancelled := payload.Cancelled ||
			sr == "cancelled" || sr == "canceled" || sr == "aborted" ||
			st == "cancelled" || st == "canceled" || st == "aborted"
		isError := sr == "error" || st == "error"

		wantLiveUpdate = true
		liveTerminal = true
		if sid != "" && !isCancelled && !isError {
			wantAlert = true
			alertKind = protocol.PushEventDone
			alertSessionID = sid
		}

	case protocol.EventSessionError:
		var payload protocol.SessionErrorPayload
		if err := json.Unmarshal(env.Payload, &payload); err != nil {
			return
		}
		if payload.Recoverable {
			return
		}
		sid := strings.TrimSpace(env.SessionID)
		if sid == "" {
			return
		}
		d.mu.Lock()
		delete(d.planProgress, sid)
		d.mu.Unlock()
		wantAlert = true
		alertKind = protocol.PushEventError
		alertSessionID = sid
		wantLiveUpdate = true
		liveTerminal = true

	case protocol.EventPeerMessage:
		var payload protocol.PeerMessagePayload
		if err := json.Unmarshal(env.Payload, &payload); err != nil {
			return
		}
		if payload.Message.Kind != protocol.PeerMsgAlert {
			return
		}
		sid := strings.TrimSpace(payload.Message.ToSessionID)
		if sid == "" {
			sid = strings.TrimSpace(env.SessionID)
		}
		if sid == "" {
			sid = strings.TrimSpace(payload.Message.FromSessionID)
		}
		if sid == "" {
			return
		}
		wantAlert = true
		alertKind = protocol.PushEventPeerAlert
		alertSessionID = sid

	case protocol.EventTurnStarted:
		if sid := strings.TrimSpace(env.SessionID); sid != "" {
			d.mu.Lock()
			delete(d.planProgress, sid)
			d.mu.Unlock()
		}
		wantLiveUpdate = true

	case protocol.EventApprovalResolved, protocol.EventSessionUpdated:
		wantLiveUpdate = true
		liveTerminal = env.Type == protocol.EventSessionUpdated

	case protocol.EventPlanUpdated:
		sid := strings.TrimSpace(env.SessionID)
		if sid == "" {
			return
		}
		var payload protocol.PlanUpdatedPayload
		if err := json.Unmarshal(env.Payload, &payload); err != nil {
			return
		}
		done := 0
		for _, step := range payload.Steps {
			st := strings.ToLower(strings.TrimSpace(step.Status))
			if st == "completed" || st == "done" {
				done++
			}
		}
		nextCount := planProgressCount{done: done, total: len(payload.Steps)}
		d.mu.Lock()
		prevCount, hadPrev := d.planProgress[sid]
		if nextCount.total == 0 {
			delete(d.planProgress, sid)
		} else {
			d.planProgress[sid] = nextCount
		}
		d.mu.Unlock()
		if hadPrev && prevCount == nextCount {
			return
		}
		if !hadPrev && nextCount.total == 0 {
			return
		}
		wantLiveUpdate = true
		isPlanProgressOnly = true

	default:
		return
	}

	var (
		relaySender    transport.RelayPushSender
		relayConnected bool
		directSender   transport.RelayPushSender
		directOK       bool
	)
	if d.senderProvider != nil {
		relaySender, relayConnected = d.senderProvider()
	}
	if d.directAPNSProvider != nil {
		directSender, directOK, _ = d.directAPNSProvider()
	}
	hasDirectAPNS := directOK && directSender != nil
	hasRelay := relayConnected && relaySender != nil
	if !hasDirectAPNS && !hasRelay {
		return
	}

	ctx, cancel := d.newDispatchContext()
	defer cancel()

	devices, err := d.store.ListPushDevices(ctx)
	if err != nil || len(devices) == 0 {
		return
	}

	var items []outboundPushItem

	// Load triggering session once for muted/archived/ephemeral filtering.
	var (
		triggerSess    protocol.Session
		hasTriggerSess bool
	)
	triggerSID := alertSessionID
	if triggerSID == "" {
		triggerSID = strings.TrimSpace(env.SessionID)
	}
	if triggerSID != "" {
		if s, sErr := d.store.GetSession(ctx, triggerSID); sErr == nil {
			triggerSess = s
			hasTriggerSess = true
		}
	}

	// 1. Build sanitized alert pushes for eligible devices.
	if wantAlert {
		var (
			sess    protocol.Session
			sessErr error
		)
		if hasTriggerSess && triggerSID == alertSessionID {
			sess = triggerSess
		} else {
			sess, sessErr = d.store.GetSession(ctx, alertSessionID)
		}
		if sessErr == nil && (sess.Muted || sess.Archived || (sess.Ephemeral && alertKind != protocol.PushEventApproval)) {
			// Muted, archived, and non-approval ephemeral subagent sessions never trigger remote alert pushes.
			wantAlert = false
		}
		if wantAlert {
			projectName := ""
			if sessErr == nil && strings.TrimSpace(sess.ProjectID) != "" {
				if proj, pErr := d.store.GetProject(ctx, sess.ProjectID); pErr == nil {
					projectName = sanitizePushContextLabel(proj.Name)
				}
			}
			// Re-classify approval boundary with workspace root if not explicitly set.
			if alertKind == protocol.PushEventApproval && triggerApproval != nil && triggerApproval.Boundary == "" && sessErr == nil {
				wsRoot := d.resolveSessionWorkspaceRoot(ctx, sess)
				alertBoundary = protocol.ClassifyApprovalBoundary(*triggerApproval, wsRoot)
			}
			for _, dev := range devices {
				if dev.Disabled || strings.TrimSpace(dev.AlertToken) == "" {
					continue
				}
				if !dev.Prefs.AllowsEvent(alertKind) {
					continue
				}
				notif, ok := d.buildAlertNotification(dev, alertKind, alertSessionID, projectName, alertBoundary, env.Seq)
				if !ok {
					continue
				}
				items = append(items, outboundPushItem{
					deviceID: dev.DeviceID,
					notif:    notif,
				})
			}
		}
	}

	// 2. Build sanitized APNs Live Activity pushes for eligible iOS devices.
	if wantLiveUpdate && hasTriggerSess && triggerSess.Ephemeral &&
		env.Type != protocol.EventApprovalRequested &&
		env.Type != protocol.EventApprovalResolved &&
		triggerSess.Status != protocol.SessionWaitingApproval {
		// Non-approval lifecycle transitions on ephemeral subagents must never trigger
		// or dismiss iOS Live Activities (Dynamic Island).
		wantLiveUpdate = false
	}
	if wantLiveUpdate {
		var eligibleLA []store.StoredPushDevice
		for _, dev := range devices {
			if dev.Disabled || dev.Platform != protocol.PushPlatformAPNs {
				continue
			}
			if !dev.Prefs.Enabled || !dev.Prefs.LiveActivityEnabled {
				continue
			}
			if strings.TrimSpace(dev.LiveActivityToken) == "" && strings.TrimSpace(dev.LiveActivityStartToken) == "" {
				continue
			}
			eligibleLA = append(eligibleLA, dev)
		}
		if len(eligibleLA) > 0 {
			laState := d.computeSanitizedLiveState(ctx, triggerApproval)
			nowTime := time.Now().UTC()
			nowUnix := nowTime.Unix()
			for _, dev := range eligibleLA {
				if isPlanProgressOnly {
					d.mu.Lock()
					lastPlanAt := d.lastPlanPushAt[dev.DeviceID]
					d.mu.Unlock()
					if !lastPlanAt.IsZero() && nowTime.Sub(lastPlanAt) < planProgressMinPushInterval {
						continue
					}
				}
				item, ok := d.buildLiveActivityItem(dev, laState, nowUnix, liveTerminal)
				if ok {
					items = append(items, item)
				}
			}
		}
	}

	if len(items) == 0 {
		return
	}

	var directItems []outboundPushItem
	var relayItems []outboundPushItem
	for _, it := range items {
		if strings.EqualFold(it.notif.Platform, string(protocol.PushPlatformAPNs)) && hasDirectAPNS {
			directItems = append(directItems, it)
		} else if hasRelay {
			relayItems = append(relayItems, it)
		}
	}

	if len(directItems) > 0 {
		d.dispatchBatch(ctx, env.Type, directSender, directItems, false, isPlanProgressOnly)
	}
	if len(relayItems) > 0 {
		d.dispatchBatch(ctx, env.Type, relaySender, relayItems, true, isPlanProgressOnly)
	}
}

func (d *PushDispatcher) dispatchBatch(
	ctx context.Context,
	eventType protocol.EventType,
	sender transport.RelayPushSender,
	items []outboundPushItem,
	isRelay bool,
	isPlanProgressOnly bool,
) {
	notifications := make([]transport.RelayPushNotification, len(items))
	for i, it := range items {
		notifications[i] = it.notif
	}

	results, unsupported, sendErr := sender.SendPush(ctx, notifications)
	if sendErr != nil {
		slog.Debug("push dispatch failed", "event", eventType, "relay", isRelay, "err", sendErr)
		return
	}
	if isRelay && unsupported {
		d.mu.Lock()
		d.unsupported = true
		d.unsupportedReason = "relay_push_unsupported"
		d.mu.Unlock()
		return
	}

	now := time.Now().UTC()
	d.mu.Lock()
	if isRelay {
		d.unsupported = false
		d.unsupportedReason = ""
	}
	for _, it := range items {
		if it.isLiveActivity {
			d.lastLiveFingerprint[it.deviceID] = it.liveFingerprint
			d.liveActivityActive[it.deviceID] = it.liveActive
			if isPlanProgressOnly {
				d.lastPlanPushAt[it.deviceID] = now
			}
		}
	}
	d.mu.Unlock()

	d.processPushResults(ctx, items, results)
}

func (d *PushDispatcher) processPushResults(ctx context.Context, items []outboundPushItem, results []transport.RelayPushResult) {
	now := time.Now().UTC()

	deviceByToken := make(map[string]string, len(items))
	for _, it := range items {
		deviceByToken[it.notif.Token] = it.deviceID
	}

	for i, res := range results {
		tok := strings.TrimSpace(res.Token)
		devID := deviceByToken[tok]
		if devID == "" && i < len(items) {
			devID = items[i].deviceID
			if tok == "" {
				tok = items[i].notif.Token
			}
		}
		if devID == "" {
			continue
		}

		if res.Status >= 200 && res.Status < 300 {
			_ = d.store.RecordPushDelivery(ctx, devID, now, "")
			continue
		}

		reason := strings.TrimSpace(res.Reason)
		if reason == "" {
			reason = fmt.Sprintf("HTTP %d", res.Status)
		}
		if isInvalidPushTokenResult(res) {
			_ = d.store.ClearInvalidPushToken(ctx, devID, tok, reason)
			continue
		}
		_ = d.store.RecordPushDelivery(ctx, devID, time.Time{}, reason)
	}
}

func isInvalidPushTokenResult(res transport.RelayPushResult) bool {
	if res.Status == 410 {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(res.Reason))
	if low == "" {
		return false
	}
	for _, marker := range []string{
		"unregistered",
		"baddevicetoken",
		"devicetokennotfortopic",
		"invalidregistration",
		"notregistered",
		"mismatchsenderid",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

func (d *PushDispatcher) resolveSessionWorkspaceRoot(ctx context.Context, sess protocol.Session) string {
	if sess.SourceContext != nil && strings.TrimSpace(sess.SourceContext.WorktreePath) != "" {
		return strings.TrimSpace(sess.SourceContext.WorktreePath)
	}
	if strings.TrimSpace(sess.WorktreeID) != "" {
		if wt, err := d.store.GetWorktree(ctx, sess.WorktreeID); err == nil && strings.TrimSpace(wt.Path) != "" {
			return strings.TrimSpace(wt.Path)
		}
	}
	if strings.TrimSpace(sess.ProjectID) != "" {
		if proj, err := d.store.GetProject(ctx, sess.ProjectID); err == nil && strings.TrimSpace(proj.RootPath) != "" {
			return strings.TrimSpace(proj.RootPath)
		}
	}
	return ""
}

func (d *PushDispatcher) buildAlertNotification(
	dev store.StoredPushDevice,
	kind protocol.PushEventKind,
	sessionID string,
	projectName string,
	boundary protocol.ApprovalBoundary,
	seq uint64,
) (transport.RelayPushNotification, bool) {
	title, body := localizedSanitizedAlertCopy(dev.Locale, kind, d.hostName, projectName, boundary)
	deepLink := buildPushDeepLink(kind, sessionID)
	collapseID := buildCollapseID(kind, sessionID)

	env := string(dev.Environment)
	if env == "" {
		env = string(protocol.PushEnvProduction)
	}

	switch dev.Platform {
	case protocol.PushPlatformAPNs:
		interruptionLevel := "time-sensitive"
		if kind == protocol.PushEventDone {
			interruptionLevel = "active"
		}
		payload := map[string]any{
			"aps": map[string]any{
				"alert": map[string]any{
					"title": title,
					"body":  body,
				},
				"sound":              "default",
				"interruption-level": interruptionLevel,
				"thread-id":          sessionID,
			},
			"skein_event": string(kind),
			"session_id":  sessionID,
			"host_id":     d.hostID,
			"deep_link":   deepLink,
			"boundary":    string(boundary),
			"seq":         seq,
		}
		return transport.RelayPushNotification{
			Platform:    string(protocol.PushPlatformAPNs),
			Token:       dev.AlertToken,
			Environment: env,
			PushType:    "alert",
			Topic:       dev.Topic,
			CollapseID:  collapseID,
			Priority:    10,
			Payload:     payload,
		}, true

	case protocol.PushPlatformFCM:
		channelID := androidAlertChannelID
		if kind == protocol.PushEventDone {
			channelID = androidCompletionChannelID
		}
		payload := map[string]any{
			"notification": map[string]any{
				"title": title,
				"body":  body,
			},
			"data": map[string]any{
				"skein_event": string(kind),
				"session_id":  sessionID,
				"host_id":     d.hostID,
				"deep_link":   deepLink,
				"boundary":    string(boundary),
				"seq":         strconv.FormatUint(seq, 10),
				"title":       title,
				"body":        body,
			},
			"android": map[string]any{
				"priority": "high",
				"notification": map[string]any{
					"channel_id": channelID,
				},
			},
		}
		return transport.RelayPushNotification{
			Platform:    string(protocol.PushPlatformFCM),
			Token:       dev.AlertToken,
			Environment: env,
			PushType:    "alert",
			Topic:       dev.Topic,
			CollapseID:  collapseID,
			Priority:    10,
			Payload:     payload,
		}, true

	default:
		return transport.RelayPushNotification{}, false
	}
}

type sanitizedLiveRow struct {
	SessionID       string `json:"sessionId"`
	HostName        string `json:"hostName"`
	ProjectName     string `json:"projectName"`
	Title           string `json:"title"`
	Harness         string `json:"harness"`
	Phase           string `json:"phase"`
	UpdatedAtUnixMs int64  `json:"updatedAtUnixMs"`
}

type sanitizedLiveState struct {
	Active               bool
	SessionID            string
	HostName             string
	ProjectName          string
	Title                string
	Harness              protocol.HarnessKind
	Status               string
	PlanDone             int
	PlanTotal            int
	PendingApprovalCount int
	TopApprovalBoundary  string
	RunningSessionCount  int
	UpdatedAtUnixMs      int64
	Rows                 []sanitizedLiveRow
	ActiveCount          int
	AttentionCount       int
	FailedCount          int
	PrimaryPhase         string
}

func (d *PushDispatcher) computeSanitizedLiveState(ctx context.Context, triggerApproval *protocol.ApprovalRequest) sanitizedLiveState {
	out := sanitizedLiveState{
		HostName:     d.hostName,
		Status:       liveStatusIdle,
		PrimaryPhase: livePhaseCompleted,
	}

	sessions, err := d.store.ListSessions(ctx, "", false)
	if err != nil {
		return out
	}

	projectNames := make(map[string]string)
	if projects, pErr := d.store.ListProjects(ctx); pErr == nil {
		for _, p := range projects {
			projectNames[p.ID] = sanitizePushContextLabel(p.Name)
		}
	}

	approvalsBySession := make(map[string][]protocol.ApprovalRequest)
	if d.approvals != nil {
		for _, req := range d.approvals.ListPending("") {
			sid := strings.TrimSpace(req.SessionID)
			if sid != "" {
				approvalsBySession[sid] = append(approvalsBySession[sid], req)
			}
		}
	}
	if triggerApproval != nil && strings.TrimSpace(triggerApproval.SessionID) != "" {
		sid := strings.TrimSpace(triggerApproval.SessionID)
		found := false
		for _, existing := range approvalsBySession[sid] {
			if existing.ApprovalID != "" && existing.ApprovalID == triggerApproval.ApprovalID {
				found = true
				break
			}
		}
		if !found {
			approvalsBySession[sid] = append(approvalsBySession[sid], *triggerApproval)
		}
	}

	// Exclude muted and archived sessions completely; exclude ephemeral subagents
	// unless they actively have pending user approvals.
	activeSessions := make([]protocol.Session, 0, len(sessions))
	for _, sess := range sessions {
		if strings.TrimSpace(sess.ID) == "" || sess.Muted || sess.Archived {
			continue
		}
		if sess.Ephemeral && sess.Status != protocol.SessionWaitingApproval && len(approvalsBySession[sess.ID]) == 0 {
			continue
		}
		activeSessions = append(activeSessions, sess)
	}
	sort.SliceStable(activeSessions, func(i, j int) bool {
		if activeSessions[i].UpdatedAt.Equal(activeSessions[j].UpdatedAt) {
			return activeSessions[i].ID < activeSessions[j].ID
		}
		return activeSessions[i].UpdatedAt.After(activeSessions[j].UpdatedAt)
	})

	type waitingEntry struct {
		sess      protocol.Session
		phase     string
		approvals []protocol.ApprovalRequest
	}
	var (
		waitingApprovals []waitingEntry
		waitingInputs    []waitingEntry
		runningSessions  []protocol.Session
		errorSessions    []protocol.Session
		idleSessions     []protocol.Session
		totalApprovals   int
	)

	for _, sess := range activeSessions {
		apprs := approvalsBySession[sess.ID]
		if len(apprs) == 0 && (sess.Status == protocol.SessionWaitingApproval || sess.UnreadApprovals > 0) {
			if digest, dErr := d.store.GetSessionDigest(ctx, sess.ID); dErr == nil && digest.PendingApproval != nil {
				apprs = []protocol.ApprovalRequest{*digest.PendingApproval}
			}
		}
		effectiveApprovals := max(sess.UnreadApprovals, len(apprs))
		if sess.Status == protocol.SessionWaitingApproval || effectiveApprovals > 0 {
			if effectiveApprovals == 0 {
				effectiveApprovals = 1
			}
			totalApprovals += effectiveApprovals
			if len(apprs) > 0 && isPushApprovalQuestion(apprs[0]) {
				waitingInputs = append(waitingInputs, waitingEntry{sess: sess, phase: livePhaseWaitingInput, approvals: apprs})
			} else {
				waitingApprovals = append(waitingApprovals, waitingEntry{sess: sess, phase: livePhaseWaitingApproval, approvals: apprs})
			}
			continue
		}
		switch sess.Status {
		case protocol.SessionError:
			errorSessions = append(errorSessions, sess)
		case protocol.SessionRunning:
			runningSessions = append(runningSessions, sess)
		default:
			idleSessions = append(idleSessions, sess)
		}
	}

	waitingAll := append(waitingApprovals, waitingInputs...)
	attentionCount := len(waitingAll)
	activeCount := attentionCount + len(runningSessions)

	const maxRows = 5
	buildRow := func(sess protocol.Session, phase string) sanitizedLiveRow {
		projName := projectNames[sess.ProjectID]
		var ts int64
		if !sess.UpdatedAt.IsZero() {
			ts = sess.UpdatedAt.UTC().UnixMilli()
		}
		return sanitizedLiveRow{
			SessionID:       sess.ID,
			HostName:        d.hostName,
			ProjectName:     projName,
			Title:           projName, // NEVER leak raw session title / prompt to untrusted APNs/Relay!
			Harness:         string(sess.Harness),
			Phase:           phase,
			UpdatedAtUnixMs: ts,
		}
	}

	var rows []sanitizedLiveRow
	appendRow := func(r sanitizedLiveRow) {
		if len(rows) < maxRows {
			rows = append(rows, r)
		}
	}

	switch {
	case activeCount > 0:
		for _, item := range waitingAll {
			appendRow(buildRow(item.sess, item.phase))
		}
		for _, sess := range runningSessions {
			appendRow(buildRow(sess, livePhaseRunning))
		}
	case len(errorSessions) > 0:
		for _, sess := range errorSessions {
			appendRow(buildRow(sess, livePhaseFailed))
		}
	case len(idleSessions) > 0:
		appendRow(buildRow(idleSessions[0], livePhaseCompleted))
	}

	failedCount := 0
	for _, r := range rows {
		if r.Phase == livePhaseFailed {
			failedCount++
		}
	}

	out.PendingApprovalCount = totalApprovals
	out.RunningSessionCount = len(runningSessions)
	out.Rows = rows
	out.ActiveCount = activeCount
	out.AttentionCount = attentionCount
	out.FailedCount = failedCount

	var primary *protocol.Session
	switch {
	case len(waitingAll) > 0:
		primary = &waitingAll[0].sess
		out.Active = true
		out.Status = liveStatusWaitingApproval
		out.PrimaryPhase = waitingAll[0].phase
		if len(waitingAll[0].approvals) > 0 {
			top := waitingAll[0].approvals[0]
			b := top.Boundary
			if b == "" {
				b = protocol.ClassifyApprovalBoundary(top, d.resolveSessionWorkspaceRoot(ctx, *primary))
			}
			out.TopApprovalBoundary = string(b)
		}
	case len(runningSessions) > 0:
		primary = &runningSessions[0]
		out.Active = true
		out.Status = liveStatusRunning
		out.PrimaryPhase = livePhaseRunning
	case len(errorSessions) > 0:
		primary = &errorSessions[0]
		out.Active = false
		out.Status = liveStatusError
		out.PrimaryPhase = livePhaseFailed
	case len(idleSessions) > 0:
		primary = &idleSessions[0]
		out.Active = false
		out.Status = liveStatusIdle
		out.PrimaryPhase = livePhaseCompleted
	default:
		return out
	}

	out.SessionID = primary.ID
	out.ProjectName = projectNames[primary.ProjectID]
	out.Title = out.ProjectName // NEVER leak raw session title / prompt to APNs/Relay!
	out.Harness = primary.Harness
	if out.Active {
		d.mu.Lock()
		if progress, ok := d.planProgress[primary.ID]; ok && progress.total > 0 {
			out.PlanDone = progress.done
			out.PlanTotal = progress.total
		}
		d.mu.Unlock()
	}
	if !primary.UpdatedAt.IsZero() {
		out.UpdatedAtUnixMs = primary.UpdatedAt.UTC().UnixMilli()
	}
	return out
}

func (d *PushDispatcher) buildLiveActivityItem(
	dev store.StoredPushDevice,
	la sanitizedLiveState,
	nowUnixSec int64,
	terminalEvent bool,
) (outboundPushItem, bool) {
	d.mu.Lock()
	prevFP := d.lastLiveFingerprint[dev.DeviceID]
	wasActive := d.liveActivityActive[dev.DeviceID]
	d.mu.Unlock()

	var (
		token     string
		eventName string
	)
	if la.Active {
		if strings.TrimSpace(dev.LiveActivityToken) != "" {
			token = dev.LiveActivityToken
			eventName = "update"
		} else if strings.TrimSpace(dev.LiveActivityStartToken) != "" {
			token = dev.LiveActivityStartToken
			eventName = "start"
		} else {
			return outboundPushItem{}, false
		}
	} else {
		// Never push-to-start an inactive Live Activity; only end an existing Live Activity token.
		if strings.TrimSpace(dev.LiveActivityToken) == "" {
			return outboundPushItem{}, false
		}
		if !wasActive && !terminalEvent {
			return outboundPushItem{}, false
		}
		token = dev.LiveActivityToken
		eventName = "end"
	}

	fp := buildLiveActivityFingerprint(eventName, la)
	if fp == prevFP {
		return outboundPushItem{}, false
	}

	locale := strings.TrimSpace(dev.Locale)
	if locale == "" {
		locale = "en-US"
	}
	rows := la.Rows
	if rows == nil {
		rows = []sanitizedLiveRow{}
	}

	// Keys MUST match SkeinAgentActivityAttributes.ContentState camelCase CodingKeys.
	// Sensitive fields (activeTool, planCurrentStep, topApprovalSummary) are strictly blanked;
	// only non-sensitive numeric plan progress counters (planDone/planTotal) are included.
	contentState := map[string]any{
		"active":               la.Active,
		"sessionId":            la.SessionID,
		"hostName":             la.HostName,
		"projectName":          la.ProjectName,
		"title":                la.Title,
		"harness":              string(la.Harness),
		"status":               la.Status,
		"activeTool":           "",
		"planDone":             la.PlanDone,
		"planTotal":            la.PlanTotal,
		"planCurrentStep":      "",
		"pendingApprovalCount": la.PendingApprovalCount,
		"topApprovalBoundary":  la.TopApprovalBoundary,
		"topApprovalSummary":   "",
		"runningSessionCount":  la.RunningSessionCount,
		"updatedAtUnixMs":      la.UpdatedAtUnixMs,
		"themeId":              defaultLiveActivityThemeID,
		"locale":               locale,
		"rows":                 rows,
		"activeCount":          la.ActiveCount,
		"attentionCount":       la.AttentionCount,
		"failedCount":          la.FailedCount,
		"primaryPhase":         la.PrimaryPhase,
	}

	aps := map[string]any{
		"timestamp":     nowUnixSec,
		"event":         eventName,
		"content-state": contentState,
	}
	if eventName == "start" {
		aps["attributes-type"] = liveActivityAttributesType
		aps["attributes"] = map[string]any{
			"activityGroupId": liveActivityActivityGroupID,
		}
	} else if eventName == "end" {
		aps["dismissal-date"] = nowUnixSec + liveActivityEndDismissalSec
	}

	env := string(dev.Environment)
	if env == "" {
		env = string(protocol.PushEnvProduction)
	}

	return outboundPushItem{
		deviceID:        dev.DeviceID,
		isLiveActivity:  true,
		liveFingerprint: fp,
		liveActive:      la.Active,
		notif: transport.RelayPushNotification{
			Platform:    string(protocol.PushPlatformAPNs),
			Token:       token,
			Environment: env,
			PushType:    "liveactivity",
			Topic:       liveActivityTopic(dev.Topic),
			Priority:    10,
			Payload: map[string]any{
				"aps": aps,
			},
		},
	}, true
}

func buildLiveActivityFingerprint(eventName string, la sanitizedLiveState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s|%t|%s|%s|%s|%d/%d|%d|%s|%d|%d|%d|%d",
		eventName, la.Active, la.SessionID, la.Status, la.PrimaryPhase,
		la.PlanDone, la.PlanTotal,
		la.PendingApprovalCount, la.TopApprovalBoundary, la.RunningSessionCount,
		la.ActiveCount, la.AttentionCount, la.FailedCount,
	)
	for _, r := range la.Rows {
		fmt.Fprintf(&b, "|%s:%s", r.SessionID, r.Phase)
	}
	return b.String()
}

func liveActivityTopic(baseTopic string) string {
	trimmed := strings.TrimSpace(baseTopic)
	if trimmed == "" {
		return ""
	}
	if strings.HasSuffix(trimmed, liveActivityTopicSuffix) {
		return trimmed
	}
	return trimmed + liveActivityTopicSuffix
}

func isPushApprovalQuestion(req protocol.ApprovalRequest) bool {
	return req.Kind == protocol.ApprovalQuestion ||
		req.Boundary == protocol.BoundaryQuestion ||
		len(req.Questions) > 0
}

func buildPushDeepLink(kind protocol.PushEventKind, sessionID string) string {
	if kind == protocol.PushEventApproval {
		return "skein://approvals"
	}
	trimmed := strings.TrimSpace(sessionID)
	if trimmed == "" {
		return "skein://sessions"
	}
	return "skein://session/" + url.PathEscape(trimmed)
}

func buildCollapseID(kind protocol.PushEventKind, sessionID string) string {
	raw := fmt.Sprintf("skein-%s-%s", kind, strings.TrimSpace(sessionID))
	if len(raw) <= maxAPNsCollapseIDBytes {
		return raw
	}
	return raw[:maxAPNsCollapseIDBytes]
}

func sanitizePushContextLabel(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	runes := 0
	for _, r := range trimmed {
		if r == '\r' || r == '\n' || r == '\t' || r == '/' || r == '\\' || r < 0x20 {
			continue
		}
		b.WriteRune(r)
		runes++
		if runes >= maxSanitizedLabelRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func localizedSanitizedAlertCopy(
	locale string,
	kind protocol.PushEventKind,
	hostName string,
	projectName string,
	boundary protocol.ApprovalBoundary,
) (title string, body string) {
	isZH := strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
	ctxLabel := projectName
	if ctxLabel == "" {
		ctxLabel = hostName
	} else if hostName != "" && !strings.EqualFold(ctxLabel, hostName) {
		ctxLabel = projectName + " · " + hostName
	}

	switch kind {
	case protocol.PushEventApproval:
		bLabel := localizedBoundaryLabel(isZH, boundary)
		if isZH {
			title = "Skein · 等待审批"
			if ctxLabel != "" {
				body = fmt.Sprintf("%s 有一项%s操作需要确认", ctxLabel, bLabel)
			} else {
				body = fmt.Sprintf("有一项%s操作需要确认", bLabel)
			}
			return title, body
		}
		title = "Skein · Approval Required"
		if ctxLabel != "" {
			body = fmt.Sprintf("%s requires approval for %s", ctxLabel, bLabel)
		} else {
			body = fmt.Sprintf("Approval required for %s", bLabel)
		}
		return title, body

	case protocol.PushEventInput:
		if isZH {
			title = "Skein · 需要你的回复"
			if ctxLabel != "" {
				body = fmt.Sprintf("%s 中的 Agent 正在等待你的输入", ctxLabel)
			} else {
				body = "Agent 正在等待你的输入"
			}
			return title, body
		}
		title = "Skein · Input Needed"
		if ctxLabel != "" {
			body = fmt.Sprintf("An agent in %s is waiting for your input", ctxLabel)
		} else {
			body = "An agent is waiting for your input"
		}
		return title, body

	case protocol.PushEventDone:
		if isZH {
			title = "Skein · 任务已完成"
			if ctxLabel != "" {
				body = fmt.Sprintf("%s 中的一轮任务已完成", ctxLabel)
			} else {
				body = "一轮 Agent 任务已完成"
			}
			return title, body
		}
		title = "Skein · Task Completed"
		if ctxLabel != "" {
			body = fmt.Sprintf("A turn in %s has completed", ctxLabel)
		} else {
			body = "An agent turn has completed"
		}
		return title, body

	case protocol.PushEventError:
		if isZH {
			title = "Skein · 会话出错"
			if ctxLabel != "" {
				body = fmt.Sprintf("%s 中的 Agent 遇到错误，请打开应用查看", ctxLabel)
			} else {
				body = "Agent 遇到错误，请打开应用查看"
			}
			return title, body
		}
		title = "Skein · Session Error"
		if ctxLabel != "" {
			body = fmt.Sprintf("An agent in %s encountered an error", ctxLabel)
		} else {
			body = "An agent encountered an error"
		}
		return title, body

	case protocol.PushEventPeerAlert:
		if isZH {
			title = "Skein · 协作告警"
			if ctxLabel != "" {
				body = fmt.Sprintf("%s 收到一条来自协作会话的告警", ctxLabel)
			} else {
				body = "收到一条来自协作会话的告警"
			}
			return title, body
		}
		title = "Skein · Peer Alert"
		if ctxLabel != "" {
			body = fmt.Sprintf("A peer session alert arrived in %s", ctxLabel)
		} else {
			body = "A peer session alert arrived"
		}
		return title, body

	default:
		if isZH {
			return "Skein 通知", "请打开 Skein 查看最新动态"
		}
		return "Skein Notification", "Open Skein to view recent activity"
	}
}

func localizedBoundaryLabel(isZH bool, boundary protocol.ApprovalBoundary) string {
	switch boundary {
	case protocol.BoundaryDestructiveGit:
		if isZH {
			return "高危 Git/文件操作"
		}
		return "Destructive Git/FS"
	case protocol.BoundarySecrets:
		if isZH {
			return "密钥与敏感凭据"
		}
		return "Sensitive Credentials"
	case protocol.BoundaryOutsideWorkspace:
		if isZH {
			return "工作区外路径"
		}
		return "Outside Workspace"
	case protocol.BoundaryNetwork:
		if isZH {
			return "外网访问"
		}
		return "Network Access"
	case protocol.BoundaryPeerWake:
		if isZH {
			return "唤醒协作会话"
		}
		return "Peer Wake"
	case protocol.BoundaryPeerSpawn:
		if isZH {
			return "派生协作会话"
		}
		return "Peer Spawn"
	case protocol.BoundaryWorkspaceWrite:
		if isZH {
			return "工作区写入"
		}
		return "Workspace Write"
	default:
		if isZH {
			return "命令执行"
		}
		return "Command"
	}
}
