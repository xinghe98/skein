package daemon_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/transport/almarelay/relaytest"
	"github.com/xinghe98/skein/pkg/protocol"
)

type recordingPushSender struct {
	mu          sync.Mutex
	sent        []transport.RelayPushNotification
	unsupported bool
	handler     func(notifications []transport.RelayPushNotification) ([]transport.RelayPushResult, bool, error)
	notifyCh    chan struct{}
}

func newRecordingPushSender() *recordingPushSender {
	return &recordingPushSender{
		notifyCh: make(chan struct{}, 64),
	}
}

func (r *recordingPushSender) SendPush(_ context.Context, notifications []transport.RelayPushNotification) ([]transport.RelayPushResult, bool, error) {
	r.mu.Lock()
	r.sent = append(r.sent, notifications...)
	h := r.handler
	unsup := r.unsupported
	r.mu.Unlock()

	select {
	case r.notifyCh <- struct{}{}:
	default:
	}

	if h != nil {
		return h(notifications)
	}
	if unsup {
		return nil, true, nil
	}
	out := make([]transport.RelayPushResult, 0, len(notifications))
	for _, n := range notifications {
		out = append(out, transport.RelayPushResult{
			Token:  n.Token,
			Status: 200,
		})
	}
	return out, false, nil
}

func (r *recordingPushSender) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.sent)
}

func (r *recordingPushSender) snapshot() []transport.RelayPushNotification {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]transport.RelayPushNotification, len(r.sent))
	copy(out, r.sent)
	return out
}

func (r *recordingPushSender) waitForCount(t *testing.T, want int, timeout time.Duration) []transport.RelayPushNotification {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		if snap := r.snapshot(); len(snap) >= want {
			return snap
		}
		select {
		case <-r.notifyCh:
		case <-deadline.C:
			t.Fatalf("timed out waiting for %d push notifications; got %d (%+v)", want, r.count(), r.snapshot())
		}
	}
}

func dialLocalTestRPC(t *testing.T, ctx context.Context, srv *daemon.Server, token string) *testRPCClient {
	t.Helper()
	d := transport.NewLocalDialer()
	stream, err := d.Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
		Token:       token,
	})
	if err != nil {
		t.Fatalf("dial local RPC: %v", err)
	}
	cli := newTestRPCClient(stream)
	t.Cleanup(func() { _ = cli.Close() })
	var hs protocol.AuthHandshakeResponse
	if err := cli.Call(ctx, protocol.MethodAuthHandshake, protocol.AuthHandshakeRequest{
		Token:         token,
		ClientName:    "test-client",
		ClientVersion: "0.1.0",
		SchemaVersion: protocol.SchemaVersion,
	}, &hs); err != nil {
		t.Fatalf("auth.handshake: %v", err)
	}
	return cli
}

func seedPushProjectAndSessions(t *testing.T, ctx context.Context, st *store.Store) (proj protocol.Project, activeSess, mutedSess protocol.Session) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Millisecond)
	proj = protocol.Project{
		ID:            "proj_push",
		HostID:        "host-push",
		Name:          "skein-core",
		RootPath:      "/srv/skein-core",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	activeSess = protocol.Session{
		ID:         "sess_active",
		ProjectID:  proj.ID,
		WorktreeID: "wt_main",
		HostID:     "host-push",
		Title:      "SECRET_PROMPT_TITLE_DO_NOT_LEAK",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	mutedSess = protocol.Session{
		ID:         "sess_muted",
		ProjectID:  proj.ID,
		WorktreeID: "wt_main",
		HostID:     "host-push",
		Title:      "Muted Secret Session",
		Harness:    protocol.HarnessOMP,
		AccessMode: protocol.AccessAsk,
		Status:     protocol.SessionIdle,
		Muted:      true,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := st.CreateSession(ctx, activeSess); err != nil {
		t.Fatalf("CreateSession active: %v", err)
	}
	if err := st.CreateSession(ctx, mutedSess); err != nil {
		t.Fatalf("CreateSession muted: %v", err)
	}
	return proj, activeSess, mutedSess
}

func TestPushDispatcherRPCDispatchPrivacyMuteAndLiveActivity(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sender := newRecordingPushSender()
	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            t.TempDir(),
		HostID:             "host-push",
		HostName:           "studio-mac",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		PushSender:         sender,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	_, activeSess, mutedSess := seedPushProjectAndSessions(t, ctx, srv.Store())
	cli := dialLocalTestRPC(t, ctx, srv, srv.LocalToken())

	// 1. Register iOS (APNs alert + Live Activity update token, zh-CN) and Android (FCM alert, en-US).
	var iosRec protocol.PushDeviceRecord
	if err := cli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID:          "dev-ios-1",
		Platform:          protocol.PushPlatformAPNs,
		Token:             "apns-raw-secret-token-1",
		LiveActivityToken: "apns-la-raw-secret-1",
		Environment:       protocol.PushEnvSandbox,
		Topic:             "dev.skein.mobile",
		Locale:            "zh-CN",
	}, &iosRec); err != nil {
		t.Fatalf("push.register ios: %v", err)
	}
	if !iosRec.HasAlertToken || !iosRec.HasLiveActivityToken || iosRec.HasLiveActivityStartToken || iosRec.Locale != "zh-CN" {
		t.Fatalf("unexpected ios PushDeviceRecord: %+v", iosRec)
	}

	var androidRec protocol.PushDeviceRecord
	if err := cli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID: "dev-android-1",
		Platform: protocol.PushPlatformFCM,
		Token:    "fcm-raw-secret-token-1",
		Locale:   "en-US",
	}, &androidRec); err != nil {
		t.Fatalf("push.register android: %v", err)
	}

	// Verify push.status NEVER leaks raw push tokens!
	var status protocol.PushStatusResult
	if err := cli.Call(ctx, protocol.MethodPushStatus, nil, &status); err != nil {
		t.Fatalf("push.status: %v", err)
	}
	rawStatusBytes, _ := json.Marshal(status)
	rawStatusStr := string(rawStatusBytes)
	if !status.RelayConnected || !status.PushSupported || status.RegisteredDevices != 2 || len(status.Devices) != 2 {
		t.Fatalf("unexpected PushStatusResult: %+v", status)
	}
	for _, secretTok := range []string{"apns-raw-secret-token-1", "apns-la-raw-secret-1", "fcm-raw-secret-token-1"} {
		if strings.Contains(rawStatusStr, secretTok) {
			t.Fatalf("PushStatusResult leaked raw token %q: %s", secretTok, rawStatusStr)
		}
	}

	// 2. Emit EventApprovalRequested with highly sensitive command & path -> expect APNs alert + FCM alert + APNs Live Activity!
	secretCommand := "rm -rf /secret-key && export API_KEY=sk-live-9999"
	secretPath := "/home/alice/.env.production.secret"
	apprEnv, err := srv.Store().AppendEvent(ctx, activeSess.ID, "turn-1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "apr-priv-1",
		SessionID:  activeSess.ID,
		TurnID:     "turn-1",
		Kind:       protocol.ApprovalCommand,
		Boundary:   protocol.BoundaryDestructiveGit,
		Command:    secretCommand,
		FilePath:   secretPath,
		CreatedAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("AppendEvent approval: %v", err)
	}
	srv.EventHub().Publish(apprEnv)

	batch1 := sender.waitForCount(t, 3, 3*time.Second)
	var sawAPNsAlert, sawFCMAlert, sawAPNsLA bool
	for _, n := range batch1 {
		raw, _ := json.Marshal(n)
		s := string(raw)
		for _, forbidden := range []string{secretCommand, secretPath, "SECRET_PROMPT_TITLE_DO_NOT_LEAK", "sk-live-9999"} {
			if strings.Contains(s, forbidden) {
				t.Fatalf("PRIVACY VIOLATION: sensitive string %q leaked in push payload: %s", forbidden, s)
			}
		}
		switch {
		case n.Platform == "apns" && n.PushType == "alert":
			sawAPNsAlert = true
			if n.Topic != "dev.skein.mobile" || n.Environment != "sandbox" {
				t.Fatalf("unexpected APNs alert metadata: %+v", n)
			}
			if n.Payload["skein_event"] != "approval" || n.Payload["deep_link"] != "skein://approvals" || n.Payload["boundary"] != "destructive_git" {
				t.Fatalf("unexpected APNs alert payload: %+v", n.Payload)
			}
			aps := n.Payload["aps"].(map[string]any)
			if aps["interruption-level"] != "time-sensitive" {
				t.Fatalf("expected time-sensitive APNs approval alert, got %+v", aps)
			}
			alert := aps["alert"].(map[string]any)
			if !strings.Contains(alert["body"].(string), "高危 Git/文件操作") {
				t.Fatalf("expected localized zh-CN boundary label, got %+v", alert)
			}
		case n.Platform == "fcm" && n.PushType == "alert":
			sawFCMAlert = true
			data := n.Payload["data"].(map[string]any)
			if data["skein_event"] != "approval" || data["deep_link"] != "skein://approvals" || data["boundary"] != "destructive_git" {
				t.Fatalf("unexpected FCM alert data: %+v", data)
			}
			android := n.Payload["android"].(map[string]any)
			notif := android["notification"].(map[string]any)
			if notif["channel_id"] != "skein-agent-alerts" {
				t.Fatalf("expected skein-agent-alerts FCM channel, got %+v", android)
			}
		case n.Platform == "apns" && n.PushType == "liveactivity":
			sawAPNsLA = true
			if n.Topic != "dev.skein.mobile.push-type.liveactivity" {
				t.Fatalf("unexpected Live Activity topic %q", n.Topic)
			}
			aps := n.Payload["aps"].(map[string]any)
			if aps["event"] != "update" {
				t.Fatalf("expected Live Activity update event, got %+v", aps)
			}
			cs := aps["content-state"].(map[string]any)
			if cs["active"] != true || cs["status"] != "waiting_approval" || cs["topApprovalBoundary"] != "destructive_git" {
				t.Fatalf("unexpected Live Activity content-state: %+v", cs)
			}
			if cs["topApprovalSummary"] != "" || cs["activeTool"] != "" || cs["planCurrentStep"] != "" {
				t.Fatalf("expected blanked sensitive LA fields, got %+v", cs)
			}
		}
	}
	if !sawAPNsAlert || !sawFCMAlert || !sawAPNsLA {
		t.Fatalf("expected APNs alert, FCM alert, and APNs Live Activity; got apns=%v fcm=%v la=%v", sawAPNsAlert, sawFCMAlert, sawAPNsLA)
	}

	// 3. Question (input), TurnCompleted (done + LA end), SessionError (non-recoverable), PeerMsgAlert (peer_alert).
	prevCount := sender.count()
	qEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "turn-2", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "apr-q-1",
		SessionID:  activeSess.ID,
		Kind:       protocol.ApprovalQuestion,
		Questions:  []protocol.QuestionPrompt{{ID: "q1", Question: "SECRET_QUESTION_BODY_XYZ"}},
		CreatedAt:  time.Now().UTC(),
	})
	srv.EventHub().Publish(qEnv)
	afterQ := sender.waitForCount(t, prevCount+2, 3*time.Second)
	for _, n := range afterQ[prevCount:] {
		raw, _ := json.Marshal(n)
		if strings.Contains(string(raw), "SECRET_QUESTION_BODY_XYZ") {
			t.Fatalf("question prompt leaked in push payload: %s", string(raw))
		}
		if n.PushType == "alert" {
			var evName, dl string
			if n.Platform == "apns" {
				evName = n.Payload["skein_event"].(string)
				dl = n.Payload["deep_link"].(string)
			} else {
				data := n.Payload["data"].(map[string]any)
				evName = data["skein_event"].(string)
				dl = data["deep_link"].(string)
			}
			if evName != "input" || dl != "skein://session/sess_active" {
				t.Fatalf("unexpected input alert metadata: event=%q deep_link=%q", evName, dl)
			}
		}
	}

	// Resolve approval, then complete turn -> expect done alert (active / completion channel) + LA end!
	resEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "turn-2", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "apr-q-1", SessionID: activeSess.ID, Decision: protocol.DecisionAnswer, ResolvedAt: time.Now().UTC(),
	})
	srv.EventHub().Publish(resEnv)
	// Also clear first approval so unread_approvals == 0 before turn completes.
	resEnv1, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "turn-1", protocol.EventApprovalResolved, protocol.ApprovalResolution{
		ApprovalID: "apr-priv-1", SessionID: activeSess.ID, Decision: protocol.DecisionApproveOnce, ResolvedAt: time.Now().UTC(),
	})
	srv.EventHub().Publish(resEnv1)

	// Give Live Activity updates a moment to drain before asserting turn completion.
	time.Sleep(80 * time.Millisecond)
	prevCount = sender.count()
	doneEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "turn-2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-2",
		StopReason: "end_turn",
	})
	srv.EventHub().Publish(doneEnv)
	afterDone := sender.waitForCount(t, prevCount+3, 3*time.Second)
	var sawDoneAPNs, sawDoneFCM, sawLAEnd bool
	for _, n := range afterDone[prevCount:] {
		if n.Platform == "apns" && n.PushType == "alert" {
			sawDoneAPNs = true
			aps := n.Payload["aps"].(map[string]any)
			if aps["interruption-level"] != "active" || n.Payload["skein_event"] != "done" {
				t.Fatalf("unexpected APNs done alert: %+v", n.Payload)
			}
		}
		if n.Platform == "fcm" && n.PushType == "alert" {
			sawDoneFCM = true
			android := n.Payload["android"].(map[string]any)
			notif := android["notification"].(map[string]any)
			if notif["channel_id"] != "skein-agent-completion" {
				t.Fatalf("expected skein-agent-completion FCM channel, got %+v", android)
			}
		}
		if n.Platform == "apns" && n.PushType == "liveactivity" {
			aps := n.Payload["aps"].(map[string]any)
			if aps["event"] == "end" && aps["dismissal-date"] != nil {
				sawLAEnd = true
			}
		}
	}
	if !sawDoneAPNs || !sawDoneFCM || !sawLAEnd {
		t.Fatalf("expected done APNs, done FCM, and LA end; got apns=%v fcm=%v laEnd=%v", sawDoneAPNs, sawDoneFCM, sawLAEnd)
	}

	// Non-recoverable SessionError -> error push with zero secret error text leaked.
	prevCount = sender.count()
	errEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "turn-3", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: protocol.RPCError{
			Code:      protocol.CodeInternalError,
			ErrorCode: protocol.ErrInternal,
			Message:   "FATAL_SECRET_DB_PASSWORD_LEAK",
		},
		Recoverable: false,
	})
	srv.EventHub().Publish(errEnv)
	afterErr := sender.waitForCount(t, prevCount+2, 3*time.Second)
	for _, n := range afterErr[prevCount:] {
		raw, _ := json.Marshal(n)
		if strings.Contains(string(raw), "FATAL_SECRET_DB_PASSWORD_LEAK") {
			t.Fatalf("error message leaked in push payload: %s", string(raw))
		}
	}

	// PeerMessage Alert -> peer_alert push with zero raw peerMsg.Body leaked.
	prevCount = sender.count()
	peerEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "", protocol.EventPeerMessage, protocol.PeerMessagePayload{
		Message: protocol.PeerMessage{
			ID:            "pmsg-alert-1",
			ProjectID:     activeSess.ProjectID,
			FromSessionID: mutedSess.ID,
			ToSessionID:   activeSess.ID,
			Kind:          protocol.PeerMsgAlert,
			Body:          "TOP_SECRET_PEER_ALERT_BODY",
			CreatedAt:     time.Now().UTC(),
		},
	})
	srv.EventHub().Publish(peerEnv)
	afterPeer := sender.waitForCount(t, prevCount+2, 3*time.Second)
	for _, n := range afterPeer[prevCount:] {
		raw, _ := json.Marshal(n)
		if strings.Contains(string(raw), "TOP_SECRET_PEER_ALERT_BODY") {
			t.Fatalf("peer alert body leaked in push payload: %s", string(raw))
		}
	}

	// 4. Suppressed events: muted session, cancelled turn, recoverable error, non-alert peer message, auto-approved approval.
	beforeSuppressed := sender.count()
	mutedApprEnv, _ := srv.Store().AppendEvent(ctx, mutedSess.ID, "tm-1", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "apr-muted-1", SessionID: mutedSess.ID, Kind: protocol.ApprovalCommand, Command: "echo muted", CreatedAt: time.Now().UTC(),
	})
	srv.EventHub().Publish(mutedApprEnv)
	mutedDoneEnv, _ := srv.Store().AppendEvent(ctx, mutedSess.ID, "tm-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "tm-1", StopReason: "end_turn",
	})
	srv.EventHub().Publish(mutedDoneEnv)
	cancelEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "t-cancel", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t-cancel", StopReason: "cancelled",
	})
	srv.EventHub().Publish(cancelEnv)
	recErrEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "t-rec", protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: protocol.RPCError{Message: "transient"}, Recoverable: true,
	})
	srv.EventHub().Publish(recErrEnv)
	infoPeerEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "", protocol.EventPeerMessage, protocol.PeerMessagePayload{
		Message: protocol.PeerMessage{ID: "pmsg-info", ToSessionID: activeSess.ID, Kind: protocol.PeerMsgInfo, Body: "fyi"},
	})
	srv.EventHub().Publish(infoPeerEnv)
	autoApprEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "t-auto", protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "apr-auto", SessionID: activeSess.ID, Kind: protocol.ApprovalFileEdit, AutoApproved: true,
	})
	srv.EventHub().Publish(autoApprEnv)

	time.Sleep(150 * time.Millisecond)
	afterSuppressed := sender.snapshot()
	for _, n := range afterSuppressed[beforeSuppressed:] {
		if n.PushType == "alert" {
			t.Fatalf("expected zero alert pushes for suppressed/muted events, got %+v", n)
		}
	}

	// 5. Unregister Android device via RPC and verify RegisteredDevices updates.
	if err := cli.Call(ctx, protocol.MethodPushUnregister, protocol.UnregisterPushDeviceParams{
		DeviceID: "dev-android-1",
	}, nil); err != nil {
		t.Fatalf("push.unregister: %v", err)
	}
	if err := cli.Call(ctx, protocol.MethodPushStatus, nil, &status); err != nil {
		t.Fatalf("push.status after unregister: %v", err)
	}
	if status.RegisteredDevices != 1 || len(status.Devices) != 1 || status.Devices[0].DeviceID != "dev-ios-1" {
		t.Fatalf("unexpected status after unregister: %+v", status)
	}
}

func TestPushDispatcherInvalidToken410CleanupAndRelayEndToEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var (
		mu          sync.Mutex
		relayPushes []transport.RelayPushNotification
		return410   = true
		notifyCh    = make(chan struct{}, 16)
	)
	relaySrv := relaytest.New(relaytest.Options{
		PushHandler: func(notifications []transport.RelayPushNotification) ([]transport.RelayPushResult, bool) {
			mu.Lock()
			relayPushes = append(relayPushes, notifications...)
			do410 := return410
			mu.Unlock()
			select {
			case notifyCh <- struct{}{}:
			default:
			}
			results := make([]transport.RelayPushResult, 0, len(notifications))
			for _, n := range notifications {
				if do410 {
					results = append(results, transport.RelayPushResult{
						Token:  n.Token,
						Status: 410,
						Reason: "Unregistered",
					})
				} else {
					results = append(results, transport.RelayPushResult{
						Token:  n.Token,
						Status: 200,
					})
				}
			}
			return results, false
		},
	})
	defer relaySrv.Close()

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            t.TempDir(),
		HostID:             "host-relay-push",
		HostName:           "relay-box",
		DisableAutoWSS:     true,
		RelayURL:           relaySrv.URL(),
		RelayAutoBind:      true,
		SkipCatalogPrewarm: true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	if !relaySrv.WaitForAgent(5 * time.Second) {
		t.Fatal("timed out waiting for daemon outbound relay connection")
	}

	_, activeSess, _ := seedPushProjectAndSessions(t, ctx, srv.Store())
	cli := dialLocalTestRPC(t, ctx, srv, srv.LocalToken())

	var rec protocol.PushDeviceRecord
	if err := cli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID: "dev-dead-token",
		Platform: protocol.PushPlatformAPNs,
		Token:    "stale-apns-token-410",
		Topic:    "dev.skein.mobile",
	}, &rec); err != nil {
		t.Fatalf("push.register: %v", err)
	}

	// Trigger done event over real relaytest -> receives 410 Unregistered -> auto-clears token & disables device.
	doneEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	})
	srv.EventHub().Publish(doneEnv)

	select {
	case <-notifyCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for end-to-end relay push")
	}

	// Wait for store update after 410 response processing.
	deadline := time.Now().Add(3 * time.Second)
	for {
		var st protocol.PushStatusResult
		if err := cli.Call(ctx, protocol.MethodPushStatus, nil, &st); err != nil {
			t.Fatalf("push.status: %v", err)
		}
		if st.RegisteredDevices == 0 && len(st.Devices) == 1 && !st.Devices[0].HasAlertToken && st.Devices[0].LastError == "Unregistered" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected 410 Unregistered to clear token & disable device, got status=%+v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Subsequent event MUST NOT send another push to the invalidated token.
	mu.Lock()
	countBefore := len(relayPushes)
	return410 = false
	mu.Unlock()

	doneEnv2, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "t2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t2", StopReason: "end_turn",
	})
	srv.EventHub().Publish(doneEnv2)
	time.Sleep(120 * time.Millisecond)

	mu.Lock()
	countAfter := len(relayPushes)
	mu.Unlock()
	if countAfter != countBefore {
		t.Fatalf("expected no push sent after 410 invalidation, got %d -> %d", countBefore, countAfter)
	}
}

func TestPushDispatcherPairedClientRevocationAndPeerRejection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            t.TempDir(),
		HostID:             "host-sec",
		HostName:           "sec-box",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		PushSender:         newRecordingPushSender(),
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	proj, activeSess, _ := seedPushProjectAndSessions(t, ctx, srv.Store())
	adminCli := dialLocalTestRPC(t, ctx, srv, srv.LocalToken())

	// 1. Pair a remote mobile client via auth.pair_invite + auth.pair, then register a push device on that paired connection.
	var invite protocol.PairingBundle
	if err := adminCli.Call(ctx, daemon.MethodAuthPairInvite, nil, &invite); err != nil {
		t.Fatalf("auth.pair_invite: %v", err)
	}

	d := transport.NewLocalDialer()
	pairStream, err := d.Dial(ctx, transport.EndpointConfig{
		HostID:      "local",
		PrimaryMode: protocol.TransportLocal,
		Address:     srv.LoopbackWSURL(),
	})
	if err != nil {
		t.Fatalf("dial pair stream: %v", err)
	}
	pairCli := newTestRPCClient(pairStream)
	defer func() { _ = pairCli.Close() }()

	var pairResp protocol.PairExchangeResponse
	if err := pairCli.Call(ctx, protocol.MethodAuthPair, protocol.PairExchangeRequest{
		ClientName:            "Mobile iOS",
		ClientPlatform:        "ios",
		OneTimeCode:           invite.OneTimeCode,
		CertFingerprintSHA256: invite.CertFingerprintSHA256,
	}, &pairResp); err != nil {
		t.Fatalf("auth.pair: %v", err)
	}

	var devRec protocol.PushDeviceRecord
	if err := pairCli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID: "dev-paired-ios",
		Platform: protocol.PushPlatformAPNs,
		Token:    "paired-apns-tok-1",
	}, &devRec); err != nil {
		t.Fatalf("push.register from paired conn: %v", err)
	}
	if devRec.PairedClientID == "" {
		t.Fatalf("expected push device bound to paired_client_id, got %+v", devRec)
	}

	// Revoking the paired client MUST immediately delete its push device!
	if err := adminCli.Call(ctx, daemon.MethodAuthPairedRevoke, daemon.PairedRevokeParams{
		ClientID: devRec.PairedClientID,
	}, nil); err != nil {
		t.Fatalf("auth.paired_revoke: %v", err)
	}
	var stAfterRevoke protocol.PushStatusResult
	if err := adminCli.Call(ctx, protocol.MethodPushStatus, nil, &stAfterRevoke); err != nil {
		t.Fatalf("push.status after revoke: %v", err)
	}
	if stAfterRevoke.RegisteredDevices != 0 || len(stAfterRevoke.Devices) != 0 {
		t.Fatalf("expected paired client's push devices deleted on revoke, got %+v", stAfterRevoke)
	}

	// 2. Peer connection MUST be rejected from calling push.register, push.unregister, and push.status!
	peerCred, _, err := srv.PeerAuth().IssueForSession(activeSess.ID, proj.ID)
	if err != nil {
		t.Fatalf("IssueForSession peer: %v", err)
	}
	peerCli := dialLocalTestRPC(t, ctx, srv, peerCred.Token)

	if err := peerCli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID: "peer-forged", Platform: protocol.PushPlatformFCM, Token: "peer-tok",
	}, nil); !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for peer push.register, got %v", err)
	}
	if err := peerCli.Call(ctx, protocol.MethodPushStatus, nil, nil); !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for peer push.status, got %v", err)
	}
	if err := peerCli.Call(ctx, protocol.MethodPushUnregister, protocol.UnregisterPushDeviceParams{
		DeviceID: "peer-forged",
	}, nil); !protocol.IsErrorCode(err, protocol.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for peer push.unregister, got %v", err)
	}
}

func TestPushDispatcherLiveActivityStartTokenDedupAndUnsupportedReset(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	sender := newRecordingPushSender()
	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            t.TempDir(),
		HostID:             "host-la-start",
		HostName:           "la-box",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		PushSender:         sender,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	_, activeSess, _ := seedPushProjectAndSessions(t, ctx, srv.Store())
	cli := dialLocalTestRPC(t, ctx, srv, srv.LocalToken())

	// Register iOS device with ONLY live_activity_start_token (push-to-start).
	if err := cli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID:               "dev-ios-start",
		Platform:               protocol.PushPlatformAPNs,
		LiveActivityStartToken: "apns-start-token-only",
		Topic:                  "dev.skein.mobile",
		Locale:                 "en-US",
	}, nil); err != nil {
		t.Fatalf("push.register start token: %v", err)
	}

	// Emit EventTurnStarted -> sends APNs liveactivity event="start" with attributes-type and attributes.
	startEnv1, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t1", Prompt: "SECRET_TURN_PROMPT_START",
	})
	srv.EventHub().Publish(startEnv1)

	got := sender.waitForCount(t, 1, 3*time.Second)
	raw, _ := json.Marshal(got[0])
	if strings.Contains(string(raw), "SECRET_TURN_PROMPT_START") || strings.Contains(string(raw), "SECRET_PROMPT_TITLE_DO_NOT_LEAK") {
		t.Fatalf("sensitive prompt/title leaked in LA start payload: %s", string(raw))
	}
	if got[0].PushType != "liveactivity" || got[0].Token != "apns-start-token-only" {
		t.Fatalf("unexpected LA start notification: %+v", got[0])
	}
	aps := got[0].Payload["aps"].(map[string]any)
	if aps["event"] != "start" || aps["attributes-type"] != "SkeinAgentActivityAttributes" || aps["attributes"] == nil {
		t.Fatalf("expected APNs push-to-start fields, got %+v", aps)
	}

	// Emitting an identical visual state again (e.g. session.updated with same running state) MUST be coalesced/deduped!
	updatedSess, _ := srv.Store().GetSession(ctx, activeSess.ID)
	updEnv, _ := srv.Store().AppendEventPreservingUpdatedAt(ctx, activeSess.ID, "", protocol.EventSessionUpdated, updatedSess)
	srv.EventHub().Publish(updEnv)
	time.Sleep(120 * time.Millisecond)
	if sender.count() != 1 {
		t.Fatalf("expected duplicate identical Live Activity state to be deduplicated, got count=%d", sender.count())
	}

	// Mark sender unsupported -> next dispatch records unsupported=true on PushStatus, and OnRelayConnected resets it.
	sender.mu.Lock()
	sender.unsupported = true
	sender.mu.Unlock()

	if err := cli.Call(ctx, protocol.MethodPushRegister, protocol.RegisterPushDeviceParams{
		DeviceID: "dev-ios-start",
		Platform: protocol.PushPlatformAPNs,
		Token:    "apns-alert-unsup",
	}, nil); err != nil {
		t.Fatalf("push.register add alert token: %v", err)
	}
	doneEnv, _ := srv.Store().AppendEvent(ctx, activeSess.ID, "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	})
	srv.EventHub().Publish(doneEnv)

	deadline := time.Now().Add(3 * time.Second)
	for {
		var st protocol.PushStatusResult
		if err := cli.Call(ctx, protocol.MethodPushStatus, nil, &st); err != nil {
			t.Fatalf("push.status: %v", err)
		}
		if !st.PushSupported && st.UnsupportedReason == "relay_push_unsupported" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected PushSupported=false after unsupported relay reply, got %+v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}

	srv.PushDispatcher().OnRelayConnected()
	var stReset protocol.PushStatusResult
	if err := cli.Call(ctx, protocol.MethodPushStatus, nil, &stReset); err != nil {
		t.Fatalf("push.status after OnRelayConnected: %v", err)
	}
	if !stReset.PushSupported || stReset.UnsupportedReason != "" {
		t.Fatalf("expected OnRelayConnected to reset unsupported state, got %+v", stReset)
	}
}

func TestPushDispatcherDirectAPNSWithoutRelayAndPlanProgressSync(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	hub := daemon.NewEventHub(64)
	directSender := newRecordingPushSender()
	relaySender := newRecordingPushSender()
	var (
		cfgMu          sync.Mutex
		relayConnected bool
		directErr      string
	)

	shutdownCh := make(chan struct{})
	var wg sync.WaitGroup
	disp := daemon.NewPushDispatcher(daemon.PushDispatcherConfig{
		HostID:   "host-direct",
		HostName: "MacStudio",
		Store:    st,
		Hub:      hub,
		SenderProvider: func() (transport.RelayPushSender, bool) {
			cfgMu.Lock()
			ok := relayConnected
			cfgMu.Unlock()
			if !ok {
				return nil, false
			}
			return relaySender, true
		},
		DirectAPNSProvider: func() (transport.RelayPushSender, bool, string) {
			cfgMu.Lock()
			errMsg := directErr
			cfgMu.Unlock()
			if errMsg != "" {
				return nil, false, errMsg
			}
			return directSender, true, ""
		},
		ShutdownCh: shutdownCh,
		WG:         &wg,
	})
	defer func() {
		close(shutdownCh)
		wg.Wait()
	}()

	_, sess, _ := seedPushProjectAndSessions(t, ctx, st)

	if _, err := st.UpsertPushDevice(ctx, "client-ios", protocol.RegisterPushDeviceParams{
		DeviceID:          "dev-ios-direct",
		Platform:          protocol.PushPlatformAPNs,
		Token:             "apns-alert-direct-1",
		LiveActivityToken: "apns-la-direct-1",
		Environment:       protocol.PushEnvProduction,
		Topic:             "io.github.xinghe98.skein",
		Locale:            "zh-CN",
	}); err != nil {
		t.Fatalf("UpsertPushDevice ios: %v", err)
	}
	if _, err := st.UpsertPushDevice(ctx, "client-android", protocol.RegisterPushDeviceParams{
		DeviceID: "dev-android-1",
		Platform: protocol.PushPlatformFCM,
		Token:    "fcm-alert-1",
		Locale:   "en-US",
	}); err != nil {
		t.Fatalf("UpsertPushDevice android: %v", err)
	}

	// 1. With Direct APNs enabled and NO relay connected, PushStatus MUST report PushSupported=true, PushTransport="direct_apns".
	status, err := disp.Status(ctx)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !status.PushSupported || !status.DirectAPNSConfigured || status.RelayConnected || status.PushTransport != "direct_apns" || status.UnsupportedReason != "" {
		t.Fatalf("unexpected direct-only status: %+v", status)
	}

	// 2. Turn start -> Live Activity update via direct APNs even with relay disconnected.
	startEnv, err := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "t1", Prompt: "SECRET_PROMPT_BODY",
	})
	if err != nil {
		t.Fatalf("AppendEvent TurnStarted: %v", err)
	}
	hub.Publish(startEnv)

	gotStart := directSender.waitForCount(t, 1, 3*time.Second)
	if gotStart[0].PushType != "liveactivity" || gotStart[0].Token != "apns-la-direct-1" {
		t.Fatalf("unexpected start push: %+v", gotStart[0])
	}

	// 3. Plan update -> non-sensitive numeric planDone/planTotal pushed via Live Activity, zero step text leaked!
	planEnv, err := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "1", Title: "SECRET_PLAN_STEP_ONE", Status: "completed"},
			{ID: "2", Title: "SECRET_PLAN_STEP_TWO", Status: "in_progress"},
			{ID: "3", Title: "SECRET_PLAN_STEP_THREE", Status: "pending"},
		},
	})
	if err != nil {
		t.Fatalf("AppendEvent PlanUpdated: %v", err)
	}
	hub.Publish(planEnv)

	gotPlan := directSender.waitForCount(t, 2, 3*time.Second)
	planNotif := gotPlan[1]
	rawPlan, _ := json.Marshal(planNotif)
	if strings.Contains(string(rawPlan), "SECRET_PLAN_STEP") || strings.Contains(string(rawPlan), "SECRET_DIRECT_TITLE") {
		t.Fatalf("sensitive plan step or title leaked in APNs Live Activity payload: %s", string(rawPlan))
	}
	apsPlan := planNotif.Payload["aps"].(map[string]any)
	csPlan := apsPlan["content-state"].(map[string]any)
	if csPlan["planDone"] != 1 || csPlan["planTotal"] != 3 || csPlan["planCurrentStep"] != "" {
		t.Fatalf("expected planDone=1 planTotal=3 planCurrentStep='', got %+v", csPlan)
	}

	// 4. Enable relay too -> APNs routes to directSender, FCM routes to relaySender, PushTransport="direct_apns+relay".
	cfgMu.Lock()
	relayConnected = true
	cfgMu.Unlock()
	statusBoth, err := disp.Status(ctx)
	if err != nil {
		t.Fatalf("Status both: %v", err)
	}
	if !statusBoth.PushSupported || !statusBoth.DirectAPNSConfigured || !statusBoth.RelayConnected || statusBoth.PushTransport != "direct_apns+relay" {
		t.Fatalf("unexpected direct+relay status: %+v", statusBoth)
	}

	doneEnv, err := st.AppendEvent(ctx, sess.ID, "t1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID: "t1", StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent TurnCompleted: %v", err)
	}
	hub.Publish(doneEnv)

	// Direct APNs receives 2 new items (alert + liveactivity end) -> total 4.
	gotDirectDone := directSender.waitForCount(t, 4, 3*time.Second)
	var sawAlertDone, sawLAEnd bool
	for _, n := range gotDirectDone[2:] {
		if n.PushType == "alert" && n.Token == "apns-alert-direct-1" {
			sawAlertDone = true
		}
		if n.PushType == "liveactivity" && n.Token == "apns-la-direct-1" {
			apsEnd := n.Payload["aps"].(map[string]any)
			if apsEnd["event"] == "end" {
				sawLAEnd = true
			}
		}
	}
	if !sawAlertDone || !sawLAEnd {
		t.Fatalf("expected direct APNs done alert + LA end, got %+v", gotDirectDone[2:])
	}

	// Relay receives ONLY the FCM notification (not APNs).
	gotRelayDone := relaySender.waitForCount(t, 1, 3*time.Second)
	if gotRelayDone[0].Platform != "fcm" || gotRelayDone[0].Token != "fcm-alert-1" {
		t.Fatalf("expected relay to receive only FCM alert, got %+v", gotRelayDone)
	}

	// 5. Invalid APNs config without relay reports apns_config_error + DirectAPNSError.
	cfgMu.Lock()
	relayConnected = false
	directErr = "apns: key_id is required"
	cfgMu.Unlock()
	statusErr, err := disp.Status(ctx)
	if err != nil {
		t.Fatalf("Status err: %v", err)
	}
	if statusErr.PushSupported || statusErr.DirectAPNSConfigured || statusErr.UnsupportedReason != "apns_config_error" || statusErr.DirectAPNSError != "apns: key_id is required" {
		t.Fatalf("unexpected APNs config error status: %+v", statusErr)
	}
}
