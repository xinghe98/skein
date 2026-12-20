package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func assertZeroReactiveHygiene(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if got := tt.Untracked(); len(got) > 0 {
		t.Errorf("%s: unexpected untracked reads (%d): %v", label, len(got), got)
	}
	if got := tt.OwnedWrites(); len(got) > 0 {
		t.Errorf("%s: unexpected owned writes (%d): %v", label, len(got), got)
	}
	if got := tt.StaticEffects(); len(got) > 0 {
		t.Errorf("%s: unexpected static effects (%d): %v", label, len(got), got)
	}
	if got := tt.StoreWrites(); len(got) > 0 {
		t.Errorf("%s: unexpected store writes (%d): %v", label, len(got), got)
	}
}

func rgbaToStyleColor(px color.RGBA) style.Color {
	return style.Color{R: px.R, G: px.G, B: px.B, A: px.A}
}

func colorCloseRGBA(px color.RGBA, want style.Color, tol int) bool {
	dr := int(px.R) - int(want.R)
	dg := int(px.G) - int(want.G)
	db := int(px.B) - int(want.B)
	if dr < 0 {
		dr = -dr
	}
	if dg < 0 {
		dg = -dg
	}
	if db < 0 {
		db = -db
	}
	return dr <= tol && dg <= tol && db <= tol
}

// sampleDominantBackground samples interior pixels of rect (avoiding 2px border
// edges) and returns the modal RGBA color, which cleanly captures a row/tab's
// painted background fill even when text glyphs occupy parts of the rect.
func sampleDominantBackground(img *image.RGBA, r ui.Rect) color.RGBA {
	bounds := img.Bounds()
	x0 := max(bounds.Min.X, int(math.Ceil(float64(r.X)))+3)
	x1 := min(bounds.Max.X-1, int(math.Floor(float64(r.X+r.W)))-3)
	y0 := max(bounds.Min.Y, int(math.Ceil(float64(r.Y)))+3)
	y1 := min(bounds.Max.Y-1, int(math.Floor(float64(r.Y+r.H)))-3)
	counts := make(map[color.RGBA]int, 32)
	var best color.RGBA
	bestN := -1
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			px := img.RGBAAt(x, y)
			counts[px]++
			if counts[px] > bestN {
				bestN = counts[px]
				best = px
			}
		}
	}
	return best
}

// TestSelectedElementsRenderedContrastAllSixBuiltinThemes verifies [UI P0-1]
// and [UI P2-4] across all 6 built-in themes using actual rendered RGBA pixels:
// selected picker-row-*, picker-cat-*, diff-file-*, and right-tab-* render with
// SurfaceHover (never solid Accent), satisfy WCAG 2.1 AA contrast, and have 0px
// height jitter when selection moves.
func TestSelectedElementsRenderedContrastAllSixBuiltinThemes(t *testing.T) {
	builtins := BuiltinThemes()
	if len(builtins) != 6 {
		t.Fatalf("expected 6 built-in themes, got %d", len(builtins))
	}

	for ti, spec := range builtins {
		t.Run(spec.Name, func(t *testing.T) {
			app := New(Options{
				Headless:      true,
				InitialLocale: "en-US",
			})
			defer app.Close()
			app.themeIdx = ti
			app.rightPanelOpen = true
			app.rightTab = rightTabDiff
			app.notifyAll()

			tt := ui.NewTester(app.View, 1380, 860)

			// 1. Selected right-tab-0 ("Diff")
			diffTabAcc, ok := tt.AccessByRole(ui.RoleTab, "Diff")
			if !ok || !diffTabAcc.Selected {
				t.Fatalf("[%s] expected Diff tab selected; ok=%v acc=%+v", spec.Name, ok, diffTabAcc)
			}
			img := tt.Image()
			tabBg := sampleDominantBackground(img, diffTabAcc.Bounds)
			if !colorCloseRGBA(tabBg, spec.UI.SurfaceHover, 3) {
				t.Fatalf("[%s] selected right-tab-0 painted bg=%+v, want SurfaceHover (%d,%d,%d), must NOT be Accent (%d,%d,%d)",
					spec.Name, tabBg,
					spec.UI.SurfaceHover.R, spec.UI.SurfaceHover.G, spec.UI.SurfaceHover.B,
					spec.UI.Accent.R, spec.UI.Accent.G, spec.UI.Accent.B)
			}
			if colorCloseRGBA(tabBg, spec.UI.Accent, 6) {
				t.Fatalf("[%s] selected right-tab-0 collapsed to solid Accent fill bg=%+v", spec.Name, tabBg)
			}

			// 2. Selected diff-file-0 on Files tab + zero height jitter on selection switch
			app.rightTab = rightTabFiles
			app.activeFileIdx = 0
			app.notifyDiff()
			app.notifyPlan()
			tt.Frame()

			if len(app.diffFiles) < 2 {
				t.Fatalf("[%s] expected at least 2 smoke diff files, got %d", spec.Name, len(app.diffFiles))
			}
			f0Acc, ok0 := tt.AccessByRole(ui.RoleButton, app.diffFiles[0].Path)
			f1Acc, ok1 := tt.AccessByRole(ui.RoleButton, app.diffFiles[1].Path)
			if !ok0 || !ok1 {
				t.Fatalf("[%s] missing diff file buttons: ok0=%v ok1=%v", spec.Name, ok0, ok1)
			}
			if math.Abs(float64(f0Acc.Bounds.H-f1Acc.Bounds.H)) > 0.5 {
				t.Fatalf("[%s] diff-file height jitter: selected=%.1f vs resting=%.1f", spec.Name, f0Acc.Bounds.H, f1Acc.Bounds.H)
			}

			imgFiles := tt.Image()
			fileBg := sampleDominantBackground(imgFiles, f0Acc.Bounds)
			if !colorCloseRGBA(fileBg, spec.UI.SurfaceHover, 3) {
				t.Fatalf("[%s] selected diff-file-0 painted bg=%+v, want SurfaceHover", spec.Name, fileBg)
			}
			fileBgCol := rgbaToStyleColor(fileBg)
			if ratio := ContrastRatio(spec.UI.Text, fileBgCol); ratio < 4.5 {
				t.Errorf("[%s] diff-file-0 Text/renderedBg contrast %.2f < 4.5 (bg=%+v)", spec.Name, ratio, fileBg)
			}
			if ratio := ContrastRatio(spec.UI.Accent, fileBgCol); ratio < 3.0 {
				t.Errorf("[%s] diff-file-0 Accent(status)/renderedBg contrast %.2f < 3.0 (bg=%+v)", spec.Name, ratio, fileBg)
			}
			if ratio := ContrastRatio(spec.BadgeAddition, fileBgCol); ratio < 3.0 {
				t.Errorf("[%s] diff-file-0 BadgeAddition/renderedBg contrast %.2f < 3.0 (bg=%+v)", spec.Name, ratio, fileBg)
			}
			if ratio := ContrastRatio(spec.BadgeDeletion, fileBgCol); ratio < 3.0 {
				t.Errorf("[%s] diff-file-0 BadgeDeletion/renderedBg contrast %.2f < 3.0 (bg=%+v)", spec.Name, ratio, fileBg)
			}

			// Switch activeFileIdx to 1 and confirm zero height shift on row 0 & row 1.
			h0Before, h1Before := f0Acc.Bounds.H, f1Acc.Bounds.H
			app.activeFileIdx = 1
			app.notifyDiff()
			tt.Frame()
			f0After, _ := tt.AccessByRole(ui.RoleButton, app.diffFiles[0].Path)
			f1After, _ := tt.AccessByRole(ui.RoleButton, app.diffFiles[1].Path)
			if math.Abs(float64(f0After.Bounds.H-h0Before)) > 0.5 || math.Abs(float64(f1After.Bounds.H-h1Before)) > 0.5 {
				t.Fatalf("[%s] diff-file height shifted on selection move: f0 %.1f->%.1f, f1 %.1f->%.1f",
					spec.Name, h0Before, f0After.Bounds.H, h1Before, f1After.Bounds.H)
			}

			// 3. Selected picker-cat-all & picker-row-0 + zero height jitter
			app.openPicker("all")
			tt.Frame()

			catAcc, ok := tt.AccessByRole(ui.RoleTab, "All")
			if !ok || !catAcc.Selected {
				t.Fatalf("[%s] expected picker-cat-all selected; ok=%v acc=%+v", spec.Name, ok, catAcc)
			}
			var selRow, restRow ui.AccessInfo
			var foundSel, foundRest bool
			for _, acc := range tt.AccessAll() {
				if acc.Role != ui.RoleListItem || acc.Offscreen || acc.Bounds.W < 100 {
					continue
				}
				if acc.Selected && !foundSel {
					selRow = acc
					foundSel = true
				} else if !acc.Selected && !foundRest {
					restRow = acc
					foundRest = true
				}
			}
			if !foundSel || !foundRest {
				t.Fatalf("[%s] expected selected and resting picker rows; foundSel=%v foundRest=%v", spec.Name, foundSel, foundRest)
			}
			if math.Abs(float64(selRow.Bounds.H-restRow.Bounds.H)) > 0.5 {
				t.Fatalf("[%s] picker row height jitter: selected=%.1f vs resting=%.1f", spec.Name, selRow.Bounds.H, restRow.Bounds.H)
			}

			imgPicker := tt.Image()
			catBg := sampleDominantBackground(imgPicker, catAcc.Bounds)
			if !colorCloseRGBA(catBg, spec.UI.SurfaceHover, 3) {
				t.Fatalf("[%s] selected picker-cat-all painted bg=%+v, want SurfaceHover", spec.Name, catBg)
			}
			rowBg := sampleDominantBackground(imgPicker, selRow.Bounds)
			if !colorCloseRGBA(rowBg, spec.UI.SurfaceHover, 3) {
				t.Fatalf("[%s] selected picker-row-0 painted bg=%+v, want SurfaceHover", spec.Name, rowBg)
			}
			rowBgCol := rgbaToStyleColor(rowBg)
			if ratio := ContrastRatio(spec.UI.Text, rowBgCol); ratio < 4.5 {
				t.Errorf("[%s] picker-row-0 Text/renderedBg contrast %.2f < 4.5", spec.Name, ratio)
			}
			if ratio := ContrastRatio(spec.UI.TextMuted, rowBgCol); ratio < 4.5 {
				t.Errorf("[%s] picker-row-0 TextMuted/renderedBg contrast %.2f < 4.5", spec.Name, ratio)
			}
			pillBg := BlendOver(spec.UI.Accent.Alpha(0.14), rowBgCol)
			if ratio := ContrastRatio(spec.UI.Accent, pillBg); ratio < 4.5 {
				t.Errorf("[%s] picker-row-0 category pill Accent/pillBg contrast %.2f < 4.5", spec.Name, ratio)
			}

			// Verify picker row height does not shift by 2px when moving selection from 0 -> 1.
			selName := selRow.Name
			selHBefore := selRow.Bounds.H
			app.pickerIdx = 1
			app.notifyOverlay()
			tt.Frame()
			if row0After, ok := tt.AccessByRole(ui.RoleListItem, selName); ok {
				if math.Abs(float64(row0After.Bounds.H-selHBefore)) > 0.5 {
					t.Fatalf("[%s] picker row height jittered on deselect: %.1f -> %.1f", spec.Name, selHBefore, row0After.Bounds.H)
				}
			}

			// 4. Settings nav item zero height jitter between selected and resting states.
			app.closePicker()
			app.openSettings(settingsPageGeneral)
			tt.Frame()
			genAcc, okGen := tt.AccessByRole(ui.RoleTab, "General")
			appAcc, okApp := tt.AccessByRole(ui.RoleTab, "Appearance")
			if !okGen || !okApp {
				t.Fatalf("[%s] missing settings nav tabs: okGen=%v okApp=%v", spec.Name, okGen, okApp)
			}
			if math.Abs(float64(genAcc.Bounds.H-appAcc.Bounds.H)) > 0.5 {
				t.Fatalf("[%s] settings-nav height jitter: selected=%.1f vs resting=%.1f", spec.Name, genAcc.Bounds.H, appAcc.Bounds.H)
			}

			assertZeroReactiveHygiene(t, tt, "selected-contrast-"+spec.Name)
		})
	}
}

type failingSecurityDialer struct {
	mode   protocol.TransportMode
	rpcErr *protocol.RPCError
}

func (d failingSecurityDialer) Mode() protocol.TransportMode { return d.mode }
func (d failingSecurityDialer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	return nil, d.rpcErr
}

// TestSyncFromPoolEarlyReturnNotifiesSecurityAlertAndVimOverlay verifies [Code P1-1]:
// when syncFromPool receives a host cert/E2EE error with 0 projects/sessions (early
// return path), overlay/settings/shell/vim signals are notified so the blocking
// security modal renders immediately.
func TestSyncFromPoolEarlyReturnNotifiesSecurityAlertAndVimOverlay(t *testing.T) {
	cases := []struct {
		name string
		code protocol.ErrorCode
	}{
		{"CertFingerprintMismatch", protocol.ErrCertFingerprintMismatch},
		{"RelayE2EEAuthFailed", protocol.ErrRelayE2EEAuthFailed},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rpcErr := protocol.NewRPCError(
				protocol.CodeFingerprintInvalid,
				tc.code,
				"security verification failed",
				map[string]any{
					"host":     "secbox.tailnet",
					"expected": "sha256:expected1111",
					"actual":   "sha256:actual2222",
				},
			)
			pool := client.NewPool(client.PoolOptions{
				WSSDialer:            failingSecurityDialer{mode: protocol.TransportWSS, rpcErr: rpcErr},
				DisableAutoReconnect: true,
			})
			defer pool.Close()

			if err := pool.AddHost(protocol.HostInfo{
				ID:            "host-sec",
				Name:          "secbox.tailnet",
				Mode:          protocol.TransportWSS,
				Address:       "wss://secbox.tailnet:9443",
				ZeroTelemetry: true,
			}, "tok-sec"); err != nil {
				t.Fatalf("AddHost: %v", err)
			}

			app := New(Options{
				Headless:      true,
				InitialLocale: "en-US",
				Pool:          pool,
			})
			defer app.Close()

			tt := ui.NewTester(app.View, 1380, 860)

			// Trigger failing connection while pool has 0 projects & 0 sessions (early return path).
			if err := pool.ConnectHost(context.Background(), "host-sec"); err == nil {
				t.Fatalf("expected ConnectHost to fail with %s", tc.code)
			}
			app.SyncFromPool()
			tt.Frame()

			if app.securityAlert == nil {
				t.Fatalf("expected app.securityAlert to be populated")
			}
			if app.vim.Mode() != vim.ModeOverlay || app.vim.Context() != vim.CtxOverlay {
				t.Fatalf("expected Vim ModeOverlay/CtxOverlay, got %s/%s", app.vim.Mode(), app.vim.Context())
			}
			var hasAlertDialog bool
			for _, acc := range tt.AccessAll() {
				if acc.Role == ui.RoleAlertDialog {
					hasAlertDialog = true
					break
				}
			}
			if !hasAlertDialog {
				t.Fatalf("expected blocking security alert dialog to render immediately after early-return syncFromPool; texts=%v", tt.Texts())
			}
			if !tt.HasText("secbox.tailnet") {
				t.Fatalf("expected security alert modal to display offending host name; texts=%v", tt.Texts())
			}
			assertZeroReactiveHygiene(t, tt, "security-early-return-"+tc.name)
		})
	}
}

type stage3PoolMockServer struct {
	mu              sync.Mutex
	seq             atomic.Uint64
	sessionSeq      atomic.Uint64
	activeSrv       *railPipeStream
	blockCreateSess chan struct{}
	createStartedCh chan struct{}
}

func newStage3PoolMockServer() *stage3PoolMockServer {
	return &stage3PoolMockServer{
		createStartedCh: make(chan struct{}, 1),
	}
}

func (m *stage3PoolMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *stage3PoolMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &railPipeStream{r: bufio.NewReader(s2cR), rc: s2cR, w: c2sW}
	srv := &railPipeStream{r: bufio.NewReader(c2sR), rc: c2sR, w: s2cW}
	m.mu.Lock()
	m.activeSrv = srv
	m.mu.Unlock()
	go m.serve(srv)
	return cli, nil
}

func (m *stage3PoolMockServer) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) {
	m.mu.Lock()
	srv := m.activeSrv
	m.mu.Unlock()
	if srv == nil {
		return
	}
	seq := m.seq.Add(1)
	sseq := m.sessionSeq.Add(1)
	env, err := protocol.NewEventEnvelope(seq, sseq, sessionID, turnID, time.Now().UTC(), typ, payload)
	if err != nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, env)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *stage3PoolMockServer) serve(s *railPipeStream) {
	defer s.Close()
	now := time.Now().UTC()
	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
	sendOK := func(reqID json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"result":  res,
		})
		_ = s.WriteFrame(context.Background(), resp)
	}
	for {
		raw, err := s.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		reqID := append(json.RawMessage(nil), req.ID...)
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(reqID, protocol.AuthHandshakeResponse{
				HostID:        "host-s3",
				HostName:      "s3box",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    m.seq.Load(),
				ZeroTelemetry: true,
				Harnesses: []protocol.HarnessInfo{
					{Kind: protocol.HarnessCodex, DisplayName: "Codex", Available: true, Capabilities: caps},
				},
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: m.seq.Load(), HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(reqID, []protocol.Project{
				{ID: "proj-s3", HostID: "host-s3", Name: "skein-s3", RootPath: "/tmp/skein-s3", DefaultBranch: "main"},
			})
		case protocol.MethodSessionList:
			sendOK(reqID, []protocol.Session{
				{
					ID: "sess-1", ProjectID: "proj-s3", HostID: "host-s3",
					Title: "Primary thread", Harness: protocol.HarnessCodex,
					Status: protocol.SessionRunning, Capabilities: caps,
					CreatedAt: now, UpdatedAt: now,
				},
				{
					ID: "sess-2", ProjectID: "proj-s3", HostID: "host-s3",
					Title: "Sibling thread", Harness: protocol.HarnessCodex,
					Status: protocol.SessionRunning, Capabilities: caps,
					CreatedAt: now, UpdatedAt: now,
				},
			})
		case protocol.MethodSessionCreate:
			select {
			case m.createStartedCh <- struct{}{}:
			default:
			}
			m.mu.Lock()
			gate := m.blockCreateSess
			m.mu.Unlock()
			if gate != nil {
				<-gate
			}
			sendOK(reqID, protocol.Session{
				ID: "sess-new", ProjectID: "proj-s3", HostID: "host-s3",
				Title: "Created thread", Harness: protocol.HarnessCodex,
				Status: protocol.SessionIdle, Capabilities: caps,
				CreatedAt: now, UpdatedAt: now,
			})
		case protocol.MethodWorktreeList:
			sendOK(reqID, []protocol.WorktreeInfo{
				{ID: "wt-main", ProjectID: "proj-s3", Name: "main", Path: "/tmp/skein-s3", Branch: "main", BaseBranch: "main", IsMain: true},
			})
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

// TestLivePoolSyncPreservesTimelineRowsVisualFocusAndThinkingState verifies [Code P1-2]:
// live syncFromPool snapshots (including sibling-thread deltas and streaming tokens)
// preserve *threadItem/*timelineMessage identities and keep Timeline Visual editor
// focus and expanded thinking disclosures mounted without remounting visible ui.List rows.
func TestLivePoolSyncPreservesTimelineRowsVisualFocusAndThinkingState(t *testing.T) {
	srv := newStage3PoolMockServer()
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	ctx := context.Background()
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-s3",
		Name:          "s3box",
		Mode:          protocol.TransportLocal,
		Address:       "mock://s3box",
		ZeroTelemetry: true,
	}, "tok-s3"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-s3"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-s3")
	_, _ = pool.ListSessions(ctx, "host-s3", "proj-s3", false)

	// Push initial user message + thinking + assistant reply on sess-1.
	srv.pushEvent("sess-1", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID: "turn-1", Prompt: "inspect timeline stability",
	})
	srv.pushEvent("sess-1", "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-1", Delta: "Step 1 reasoning", Completed: false,
	})
	srv.pushEvent("sess-1", "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "asst-1", Role: protocol.RoleAssistant, Delta: "Initial streamed answer",
	})

	waitUntil := func(cond func() bool) {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			if cond() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitUntil(func() bool {
		snap := pool.Snapshot()
		tl := snap.Timelines["sess-1"]
		return tl != nil && len(tl.Messages) >= 2 && len(tl.Thoughts) >= 1
	})

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	tt.Frame()

	th := app.activeThread()
	if th == nil || th.ID != "sess-1" || len(th.Messages) < 2 {
		t.Fatalf("expected active sess-1 with >=2 messages, got th=%+v", th)
	}
	origThreadPtr := th
	origMsg0Ptr := th.Messages[0]
	origMsg1Ptr := th.Messages[1]

	// Expand thinking disclosure on assistant message.
	th.Messages[1].ThoughtOpen = true
	if th.Messages[1].MsgKey != "" {
		app.thoughtExpanded[th.Messages[1].MsgKey] = true
	}
	app.notifyTimeline()
	tt.Frame()
	if !tt.HasText("Step 1 reasoning") {
		t.Fatalf("expected expanded thinking content; texts=%v", tt.Texts())
	}

	// Enter Timeline Visual mode on message 0 and verify visual editor holds focus.
	app.focusedMsgIdx = 0
	app.timelineStartVisual(false)
	tt.Frame()
	if app.timelineVisualCtrl == nil || !app.timelineVisualCtrl.handle.Focused() {
		t.Fatalf("expected timeline visual editor to be focused after entering Visual mode")
	}

	// Push live streaming deltas on BOTH sibling thread sess-2 and current thread sess-1.
	srv.pushEvent("sess-2", "turn-sib", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "sib-1", Role: protocol.RoleAssistant, Delta: "background sibling token",
	})
	srv.pushEvent("sess-1", "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-1", Delta: " + Step 2 reasoning", Completed: false,
	})
	srv.pushEvent("sess-1", "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "asst-1", Role: protocol.RoleAssistant, Delta: " + live delta chunk",
	})
	waitUntil(func() bool {
		snap := pool.Snapshot()
		tl := snap.Timelines["sess-1"]
		return tl != nil && len(tl.Messages) >= 2 && strings.Contains(tl.Messages[1].Content, "live delta chunk")
	})

	app.SyncFromPool()
	tt.Frame()

	// Verify pointer preservation in syncFromPool.
	if app.activeThread() != origThreadPtr {
		t.Fatalf("syncFromPool replaced *threadItem pointer")
	}
	if app.activeThread().Messages[0] != origMsg0Ptr || app.activeThread().Messages[1] != origMsg1Ptr {
		t.Fatalf("syncFromPool replaced existing *timelineMessage pointers")
	}
	// Verify Timeline Visual editor kept focus and did NOT get dropped/remounted.
	if app.timelineVisualCtrl == nil || !app.timelineVisualCtrl.handle.Focused() {
		t.Fatalf("expected timeline visual editor to retain focus across live syncFromPool streaming deltas")
	}
	// Verify expanded thinking disclosure stayed open and updated live in place.
	if !tt.HasText("Step 2 reasoning") || !tt.HasText("live delta chunk") {
		t.Fatalf("expected live streaming thought and assistant deltas in mounted row; texts=%v", tt.Texts())
	}

	assertZeroReactiveHygiene(t, tt, "live-pool-timeline-stability")
}

// TestTimelineVisualReadOnlyContextMenuAndUnhandledKeysImmutable verifies [Code P1-3]:
// in Timeline Visual mode (ctrl.state.ReadOnly=false), the right-click context menu
// exposes ONLY Copy & Select All (zero mutating actions), editor commands cut/paste/
// delete/undo cannot mutate the message buffer, and unhandled keys do not fall through.
func TestTimelineVisualReadOnlyContextMenuAndUnhandledKeysImmutable(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil || len(th.Messages) == 0 {
		t.Fatal("expected initial smoke thread with messages")
	}
	const origText = "alpha beta gamma"
	th.Messages[0].Content = origText
	app.notifyTimeline()

	tt := ui.NewTester(app.View, 1380, 860)
	app.focusedMsgIdx = 0
	app.timelineStartVisual(false)
	tt.Frame()

	if app.timelineVisualCtrl == nil {
		t.Fatal("expected timelineVisualCtrl to be active")
	}

	// 1. Right-click context menu on timeline visual editor must expose ONLY Copy & Select All.
	editorAcc, ok := tt.AccessByRole(ui.RoleTextField, app.msgs().TimelineVisualBanner())
	if !ok {
		t.Fatalf("expected timeline visual editor RoleTextField; access=%+v", tt.AccessAll())
	}
	center := ui.Point{
		X: editorAcc.Bounds.X + editorAcc.Bounds.W/2,
		Y: editorAcc.Bounds.Y + editorAcc.Bounds.H/2,
	}
	tt.RightClickAt(center)
	menuItems := tt.Menu()
	if len(menuItems) != 2 || menuItems[0] != "Copy" || menuItems[1] != "Select All" {
		t.Fatalf("expected read-only context menu [Copy, Select All], got %v", menuItems)
	}
	// Choose Select All from context menu and ensure buffer remains immutable.
	if err := tt.ChooseMenuItem("Select All"); err != nil {
		t.Fatalf("ChooseMenuItem(Select All): %v", err)
	}
	if got := app.timelineVisualCtrl.buf.Text(); got != origText {
		t.Fatalf("buffer mutated after Select All: got %q, want %q", got, origText)
	}

	// 2. Mutating editor commands (cut/paste/delete/undo) must not mutate buffer or overwrite clipboard on cut.
	tt.SetClipboard("KEEP_CLIPBOARD")
	app.fallbackClipboard = "KEEP_CLIPBOARD"
	for _, cmd := range []string{"cut", "paste", "delete", "undo", "redo"} {
		_ = tt.Command(cmd)
		tt.Frame()
		if got := app.timelineVisualCtrl.buf.Text(); got != origText {
			t.Fatalf("buffer mutated by command %q: got %q, want %q", cmd, got, origText)
		}
		if got := app.timelineVisualCtrl.state.Buffer.String(); got != origText {
			t.Fatalf("editor.Buffer mutated by command %q: got %q, want %q", cmd, got, origText)
		}
	}
	if tt.Clipboard() != "KEEP_CLIPBOARD" {
		t.Fatalf("cut command overwrote clipboard: got %q", tt.Clipboard())
	}

	// 3. Unhandled keys & mutating chords (Delete, Enter, Tab, Cmd+X, Cmd+V, printable insert chars) must not mutate buffer.
	for _, k := range []struct {
		mods ui.Modifiers
		key  ui.Key
	}{
		{0, ui.KeyDelete},
		{0, ui.KeyBackspace},
		{0, ui.KeyEnter},
		{0, ui.KeyTab},
		{ui.Cmd, ui.KeyX},
		{ui.Cmd, ui.KeyV},
		{0, ui.KeyF12},
	} {
		tt.Key(k.mods, k.key)
		if got := app.timelineVisualCtrl.state.Buffer.String(); got != origText {
			t.Fatalf("editor.Buffer mutated by key (%v,%v): got %q", k.mods, k.key, got)
		}
	}
	tt.Type("xxddcc")
	if got := app.timelineVisualCtrl.state.Buffer.String(); got != origText {
		t.Fatalf("editor.Buffer mutated by text input: got %q", got)
	}

	// 4. Copy ("y") & Esc still work cleanly.
	tt.Type("y")
	if app.timelineVisualMsgIdx != -1 {
		t.Fatalf("expected 'y' yank to exit timeline visual mode cleanly")
	}
	if got := app.readClipboardText(); got != origText {
		t.Fatalf("expected yanked selection %q, got %q", origText, got)
	}

	assertZeroReactiveHygiene(t, tt, "timeline-visual-readonly")
}

// TestComposerPopoversPersistAcrossResizeSplitDragAndThemeSwitch verifies [Code P1-4 + UI P1-1]:
// resizing the window by 1px, dragging sidebar/right split widths, and switching theme
// keep Model Picker and Worktree Popover open and focused without remounting.
func TestComposerPopoversPersistAcrossResizeSplitDragAndThemeSwitch(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	app.rightPanelOpen = true
	app.notifyShell()
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
	tt.Advance(400 * time.Millisecond)

	// 1. Model Picker search focus persists across 1px resize, split drag, and theme cycle.
	app.openModelPicker()
	tt.Frame()
	tt.Advance(300 * time.Millisecond)

	if err := tt.Focus("Search models…"); err != nil {
		// Fall back to direct handle focus if label differs
		app.modelPickerSearchHandle.Focus()
		tt.Frame()
	}
	if !app.modelPickerSearchHandle.Focused() {
		t.Fatalf("expected model-picker-search to be focused before resize")
	}

	// 1px resize + sidebar/right split width drag + live theme switch.
	tt.Resize(1379, 860)
	app.sidebarWidth = 284
	app.sidebarWidthSig.Set(284)
	app.rightPanelWidth = 420
	app.rightPanelWidthSig.Set(420)
	app.notifyShell()
	app.themeIdx = (app.themeIdx + 1) % len(app.themes)
	app.notifyTheme()
	tt.Frame()

	if !app.modelPickerOpen.Peek() {
		t.Fatalf("expected Model Picker to stay open across resize/split/theme switch")
	}
	if !app.modelPickerSearchHandle.Focused() {
		t.Fatalf("expected model-picker-search to keep focus across 1px resize, split drag, and theme switch")
	}
	tt.Type("sonnet")
	if got := app.modelPickerQuery.Peek(); !strings.Contains(got, "sonnet") {
		t.Fatalf("expected typing after resize to enter modelPickerQuery, got %q", got)
	}
	app.closeModelPicker()
	tt.Advance(300 * time.Millisecond)

	// 2. Worktree Popover create-branch input focus persists across 1px resize, split drag, and theme switch.
	app.openWherePopover()
	app.openWhereCreateSubmenu("feat/stable")
	tt.Frame()
	tt.Advance(300 * time.Millisecond)

	app.whereCreateInputHandle.Focus()
	tt.Frame()
	if !app.whereCreateInputHandle.Focused() {
		t.Fatalf("expected where-create-branch-input to be focused before resize")
	}

	tt.Resize(1378, 860)
	app.sidebarWidth = 260
	app.sidebarWidthSig.Set(260)
	app.notifyShell()
	app.themeIdx = (app.themeIdx + 1) % len(app.themes)
	app.notifyTheme()
	tt.Frame()

	if !app.wherePopoverOpen.Peek() {
		t.Fatalf("expected Worktree Popover to stay open across resize/split/theme switch")
	}
	if !app.whereCreateInputHandle.Focused() {
		t.Fatalf("expected where-create-branch-input to retain focus across resize/split/theme switch")
	}

	assertZeroReactiveHygiene(t, tt, "composer-popovers-persist")
}

// TestDiffHunkActionNotifiesToolbarImmediatelyOffline verifies [Code P1-5]:
// Accept/Revert hunk in offline mode immediately clamps activeHunkIdx and notifies
// diffRev so the toolbar hunk counter and Keep/Revert Disabled states update right away.
func TestDiffHunkActionNotifiesToolbarImmediatelyOffline(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	app.rightPanelOpen = true
	app.rightTab = rightTabDiff
	twoHunkPatch := strings.Join([]string{
		"diff --git a/demo.go b/demo.go",
		"--- a/demo.go",
		"+++ b/demo.go",
		"@@ -1,3 +1,4 @@",
		" package demo",
		"+// hunk one",
		" func a() {}",
		" func b() {}",
		"@@ -10,3 +11,4 @@",
		" func c() {}",
		"+// hunk two",
		" func d() {}",
		" func e() {}",
		"",
	}, "\n")
	parsed, err := editor.ParsePatch(twoHunkPatch)
	if err != nil || len(parsed) == 0 {
		t.Fatalf("ParsePatch failed: err=%v len=%d", err, len(parsed))
	}
	app.parsedPatches = parsed
	app.activeFileIdx = 0
	app.activeHunkIdx = 0
	app.diffState.SetPatch(parsed[0])
	app.diffState.Refresh()
	app.notifyShell()
	app.notifyDiff()

	tt := ui.NewTester(app.View, 1380, 860)
	if len(app.diffState.Hunks()) != 2 {
		t.Fatalf("expected 2 diff hunks, got %d", len(app.diffState.Hunks()))
	}
	if !tt.HasText(app.msgs().DiffHunkPosition(1, 2)) {
		t.Fatalf("expected toolbar %q; texts=%v", app.msgs().DiffHunkPosition(1, 2), tt.Texts())
	}

	// Accept hunk 0 (offline mode): must immediately update to "Hunk 1/1".
	app.activeHunkIdx = 1
	app.handleDiffHunkAction(0, false)
	tt.Frame()

	if app.activeHunkIdx != 0 {
		t.Fatalf("expected activeHunkIdx clamped to 0, got %d", app.activeHunkIdx)
	}
	if !tt.HasText(app.msgs().DiffHunkPosition(1, 1)) {
		t.Fatalf("expected toolbar to update immediately to %q; texts=%v", app.msgs().DiffHunkPosition(1, 1), tt.Texts())
	}

	// Revert the last remaining hunk: Keep/Revert buttons must immediately disable.
	app.handleDiffHunkAction(0, true)
	tt.Frame()

	if len(app.diffState.Hunks()) != 0 {
		t.Fatalf("expected 0 remaining hunks, got %d", len(app.diffState.Hunks()))
	}
	if keepBtn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().DiffKeepHunk()); !ok || !keepBtn.Disabled {
		t.Fatalf("expected toolbar Keep button immediately disabled; ok=%v acc=%+v", ok, keepBtn)
	}
	if revBtn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().DiffRevertHunk()); !ok || !revBtn.Disabled {
		t.Fatalf("expected toolbar Revert button immediately disabled; ok=%v acc=%+v", ok, revBtn)
	}

	assertZeroReactiveHygiene(t, tt, "diff-hunk-action-offline")
}

// TestSessionCreateInFlightImmediatelyDisablesSidebarNewThreadButtons verifies [Code P1-6]:
// setting sessionCreateInFlight=true notifies sidebarRev so sidebar New Thread buttons
// immediately reflect disabled state before the RPC completes.
func TestSessionCreateInFlightImmediatelyDisablesSidebarNewThreadButtons(t *testing.T) {
	srv := newStage3PoolMockServer()
	gate := make(chan struct{})
	srv.blockCreateSess = gate

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	ctx := context.Background()
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-s3",
		Name:          "s3box",
		Mode:          protocol.TransportLocal,
		Address:       "mock://s3box",
		ZeroTelemetry: true,
	}, "tok-s3"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-s3"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-s3")
	_, _ = pool.ListSessions(ctx, "host-s3", "proj-s3", false)

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer func() {
		close(gate)
		app.Close()
	}()

	tt := ui.NewTester(app.View, 1380, 860)
	app.SyncFromPool()
	tt.Frame()

	// Verify sidebar New Thread button is enabled before create starts.
	beforeBtn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
	if !ok || beforeBtn.Disabled {
		t.Fatalf("expected enabled SidebarNewThread button before create; ok=%v acc=%+v", ok, beforeBtn)
	}

	// Launch CreateSession (blocked on gate).
	app.createNewThreadWithOptionsAndAttachments(0, "hello", protocol.HarnessCodex, protocol.AccessFullAuto, "", nil)
	tt.Frame()

	if !app.sessionCreateInFlight {
		t.Fatalf("expected sessionCreateInFlight == true while RPC is blocked")
	}
	afterBtn, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SidebarNewThread())
	if !ok || !afterBtn.Disabled {
		t.Fatalf("expected SidebarNewThread button immediately disabled while sessionCreateInFlight==true; ok=%v acc=%+v", ok, afterBtn)
	}

	assertZeroReactiveHygiene(t, tt, "session-create-inflight-sidebar")
}

// TestKeymapRecorderModalEscapeClosesFromButtonsAndSwitchesLocaleLive verifies
// [Code P1-7] and [UI P2-1]: Esc closes the recorder modal even when focus is on
// overlay buttons (Cancel/Save), and live locale switching updates all modal labels.
func TestKeymapRecorderModalEscapeClosesFromButtonsAndSwitchesLocaleLive(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	app.openSettings(settingsPageShortcuts)
	tt.Frame()

	cat := app.buildKeymapCatalog(app.currentTheme())
	if len(cat.Rows) == 0 {
		t.Fatal("expected keymap editor rows")
	}
	app.openKeymapRecorder(cat.Rows[0], false)
	tt.Frame()

	if !app.keymapEditOpen {
		t.Fatal("expected keymap recorder modal open")
	}
	if !tt.HasText(app.msgs().SettingsKeymapRecorderSaveBtn()) || !tt.HasText(app.msgs().CommonCancel()) {
		t.Fatalf("expected English recorder buttons; texts=%v", tt.Texts())
	}

	// [UI P2-1] Live locale switch updates all recorder labels immediately.
	app.setLocale("zh-CN")
	tt.Frame()
	if !tt.HasText(app.msgs().SettingsKeymapRecorderSaveBtn()) ||
		!tt.HasText(app.msgs().CommonCancel()) ||
		!tt.HasText(app.msgs().SettingsKeymapRecorderClearBtn()) ||
		!tt.HasText(app.msgs().SettingsKeymapRecorderModeLabel()) {
		t.Fatalf("expected zh-CN recorder labels after live locale switch; texts=%v", tt.Texts())
	}

	// [Code P1-7] Stop recording, focus the Cancel button inside ui.Overlay, and press Esc -> closes modal!
	app.keymapEditRecording = false
	app.notifyOverlay()
	tt.Frame()
	if err := tt.Focus(app.msgs().CommonCancel()); err != nil {
		t.Fatalf("focus Cancel button in recorder modal: %v", err)
	}
	tt.Key(0, ui.KeyEscape)
	if app.keymapEditOpen {
		t.Fatalf("expected Esc while Cancel button is focused to close keymap recorder modal")
	}

	assertZeroReactiveHygiene(t, tt, "keymap-recorder-esc-locale")
}

// TestAppWinConcurrentBindAndPostUIRaceFree verifies [Code P1-8]:
// concurrent BindWindow, window(), invalidateUI(), and postUI() calls have zero data races.
func TestAppWinConcurrentBindAndPostUIRaceFree(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	_ = tt

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				app.BindWindow(nil)
				_ = app.window()
			}
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				app.postUI(func() {})
				app.invalidateUI()
			}
		}()
	}
	wg.Wait()
}

// TestSidebarUnaffectedByUnrelatedVimKeysAndToasts verifies [UI P1-2]:
// unrelated Vim key notifications and Toasts (overlayRev) do NOT replay sidebar
// disclosure Enter/Exit transitions or reset sidebar scroll offsets.
func TestSidebarUnaffectedByUnrelatedVimKeysAndToasts(t *testing.T) {
	app := New(Options{
		Headless:      true,
		EnableMotion:  true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	// Ensure Projects view has expanded project threads.
	app.sidebarView = "projects"
	app.notifySidebar()

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
	// Let all initial mount transitions settle completely idle.
	tt.Advance(600 * time.Millisecond)
	for i := 0; i < 5 && tt.FrameRequested(); i++ {
		tt.Advance(200 * time.Millisecond)
	}

	// Trigger unrelated Vim state update (no Flash active) -> must NOT start sidebar disclosure animations.
	app.notifyVim()
	tt.Frame()
	if tt.FrameRequested() {
		t.Fatalf("unrelated notifyVim triggered animated frame request (false sidebar disclosure replay)")
	}

	// Verify Attention view Working/Settled scroll containers keep scroll state across unrelated Toasts & Vim events.
	app.sidebarView = "attention"
	if th := app.activeThread(); th != nil {
		th.PendingApproval = nil
		th.Status = protocol.SessionRunning
	}
	app.notifySidebar()
	tt.Frame()
	tt.Advance(600 * time.Millisecond)

	// Show a Toast (bumps overlayRev) and bump vimRev; Working disclosure must not unmount/re-enter.
	workingToggleBefore, okBefore := tt.Find(app.msgs().SidebarSectionWorking())
	if !okBefore {
		t.Fatalf("expected Working section toggle in Attention view")
	}
	app.showToast("unrelated status ping", false)
	app.notifyVim()
	tt.Frame()
	workingToggleAfter, okAfter := tt.Find(app.msgs().SidebarSectionWorking())
	if !okAfter || math.Abs(float64(workingToggleBefore.Y-workingToggleAfter.Y)) > 0.5 {
		t.Fatalf("Working section shifted/remounted on Toast+Vim: before=%+v after=%+v", workingToggleBefore, workingToggleAfter)
	}

	assertZeroReactiveHygiene(t, tt, "sidebar-vim-toast-isolation")
}

// TestDiffInlineHunkButtonsUpdateOnLiveLocaleSwitch verifies [UI P1-3]:
// inline Revert Hunk / Keep Hunk buttons from diffState.RenderHunkActions update
// immediately on live en-US <-> zh-CN switching.
func TestDiffInlineHunkButtonsUpdateOnLiveLocaleSwitch(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	app.rightPanelOpen = true
	app.rightTab = rightTabDiff
	app.notifyShell()
	app.notifyDiff()

	tt := ui.NewTester(app.View, 1380, 860)
	if len(app.diffState.Hunks()) == 0 {
		t.Fatal("expected at least 1 diff hunk in smoke workspace")
	}

	// Count visible Revert Hunk buttons (toolbar + inline hunk action bar >= 2).
	countButtons := func(label string) int {
		n := 0
		for _, acc := range tt.AccessAll() {
			if acc.Role == ui.RoleButton && acc.Name == label && !acc.Offscreen {
				n++
			}
		}
		return n
	}

	// Move pointer into the diff view's hunk area so DiffView mounts inline RenderHunkActions.
	diffEdAcc, ok := tt.AccessByRole(ui.RoleTextField, "New text")
	if !ok {
		t.Fatalf("expected diff viewer RoleTextField; access=%+v", tt.AccessAll())
	}
	enRevert := app.msgs().DiffRevertHunk()
	enKeep := app.msgs().DiffKeepHunk()
	foundInline := false
	for dy := float32(12); dy < diffEdAcc.Bounds.H && dy < 320; dy += 16 {
		tt.MoveTo(ui.Point{X: diffEdAcc.Bounds.X + diffEdAcc.Bounds.W/2, Y: diffEdAcc.Bounds.Y + dy})
		if countButtons(enRevert) >= 2 && countButtons(enKeep) >= 2 {
			foundInline = true
			break
		}
	}
	if !foundInline {
		t.Fatalf("expected both toolbar and inline hunk buttons in en-US after hovering diff hunk: revert=%d keep=%d",
			countButtons(enRevert), countButtons(enKeep))
	}

	// Switch live to zh-CN without calling diffState.Refresh().
	app.setLocale("zh-CN")
	tt.Frame()

	zhRevert := app.msgs().DiffRevertHunk()
	zhKeep := app.msgs().DiffKeepHunk()
	if zhRevert == enRevert || zhKeep == enKeep {
		t.Fatalf("expected distinct zh-CN hunk button strings")
	}
	if countButtons(zhRevert) < 2 || countButtons(zhKeep) < 2 || countButtons(enRevert) != 0 || countButtons(enKeep) != 0 {
		t.Fatalf("expected BOTH toolbar and inline hunk buttons updated immediately to zh-CN: zh revert=%d keep=%d (en leftover revert=%d keep=%d)",
			countButtons(zhRevert), countButtons(zhKeep), countButtons(enRevert), countButtons(enKeep))
	}

	// Switch back to en-US and verify live update works both ways.
	app.setLocale("en-US")
	tt.Frame()
	if countButtons(enRevert) < 2 || countButtons(enKeep) < 2 || countButtons(zhRevert) != 0 || countButtons(zhKeep) != 0 {
		t.Fatalf("expected BOTH toolbar and inline hunk buttons restored immediately to en-US: en revert=%d keep=%d (zh leftover revert=%d keep=%d)",
			countButtons(enRevert), countButtons(enKeep), countButtons(zhRevert), countButtons(zhKeep))
	}

	assertZeroReactiveHygiene(t, tt, "diff-inline-hunk-locale-live")
}

// TestStage3P2PolishRegressions verifies [Code P2-1], [Code P2-2], [Code P2-4],
// [Code P2-6], [UI P2-2], and [UI P2-3].
func TestStage3P2PolishRegressions(t *testing.T) {
	t.Run("OpenProjectModalRefocusesOnBrowseDirErr", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)
		app.openProjectModal(false)
		tt.Frame()

		// Move focus away from input, then simulate native browse-dir failure while mounted.
		if err := tt.Focus(app.msgs().ProjectBrowseLocalBtn()); err != nil {
			t.Fatalf("focus Browse button: %v", err)
		}
		if app.openProjHandle.Focused() {
			t.Fatalf("expected input unfocused while Browse button has focus")
		}
		app.poolMu.Lock()
		app.pendingBrowseDirDone = true
		app.pendingBrowseDirErr = errors.New("picker unavailable")
		app.poolMu.Unlock()
		app.drainPendingAsyncState()
		tt.Frame()

		if app.openProjFocusPending {
			t.Fatalf("expected openProjFocusPending consumed by modal ui.Watch")
		}
		if !app.openProjHandle.Focused() {
			t.Fatalf("expected openProjHandle refocused after browse-dir error while mounted")
		}
		assertZeroReactiveHygiene(t, tt, "p2-1-open-project-refocus")
	})

	t.Run("SettingsProjectsNewThreadCleansUpSettingsState", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		tt := ui.NewTester(app.View, 1380, 860)
		app.openSettings(settingsPageProjects)
		tt.Frame()

		// Simulate leftover whitespace/query and click New Thread on Projects page.
		// First verify button is rendered on Projects page, then set query with spaces
		// (which still stays on Projects page) so we can verify closeSettings() clears it.
		app.settingsQuery.Set("   ")
		app.notifySettings()
		tt.Frame()

		if err := tt.Click(app.msgs().SettingsProjectNewThreadBtn()); err != nil {
			t.Fatalf("click New thread in Settings -> Projects: %v", err)
		}
		if app.settingsOpen {
			t.Fatalf("expected settingsOpen == false after clicking New thread")
		}
		if got := app.settingsQuery.Peek(); got != "" {
			t.Fatalf("expected settingsQuery cleared via closeSettings(), got %q", got)
		}
		if app.vim.Context() == vim.CtxOverlay {
			t.Fatalf("expected Vim context exited from CtxOverlay after New thread")
		}
		assertZeroReactiveHygiene(t, tt, "p2-2-settings-new-thread")
	})

	t.Run("ThoughtMdOptsIsolatedPerAppInstance", func(t *testing.T) {
		a1 := New(Options{Headless: true, InitialLocale: "en-US"})
		defer a1.Close()
		a2 := New(Options{Headless: true, InitialLocale: "en-US"})
		defer a2.Close()

		o1 := a1.ensureThoughtMdOpts()
		o2 := a2.ensureThoughtMdOpts()
		if o1 == o2 || o1.Theme == o2.Theme {
			t.Fatalf("expected per-App thoughtMdOpts instances, got shared pointers")
		}
	})

	t.Run("PairingTickUpdatesCountdownAndUsesWriteClipboardText", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
		tt := ui.NewTesterWith(app.View, 1380, 860, ui.TesterOptions{Now: baseNow})
		app.openRemoteHostsModal()
		tt.Frame()

		if err := tt.Click(app.msgs().RemoteGeneratePairing()); err != nil {
			t.Fatalf("click Generate Pairing: %v", err)
		}
		if app.activePairBundle == nil {
			t.Fatal("expected activePairBundle generated")
		}
		code := app.activePairBundle.OneTimeCode

		// Advance 5 seconds and fire lightweight pairingTickRev only.
		tt.Advance(5 * time.Second)
		app.notifyPairingTick()
		tt.Frame()
		if !tt.HasText("04:55") && !tt.HasText("04:54") {
			t.Fatalf("expected countdown updated past 04:55/04:54 on pairingTickRev; texts=%v", tt.Texts())
		}

		// Copy Code button routes through writeClipboardText (populates headless fallbackClipboard).
		if err := tt.Click(app.msgs().CopyLabel()); err != nil {
			t.Fatalf("click Copy code button: %v", err)
		}
		if got := app.readClipboardText(); got != code {
			t.Fatalf("expected clipboard %q via writeClipboardText, got %q", code, got)
		}
		assertZeroReactiveHygiene(t, tt, "p2-2-pairing-tick")
	})

	t.Run("TimelineSearchCountUpdatesAndSwitchesToNoMatch", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		th := app.activeThread()
		if th == nil || len(th.Messages) < 2 {
			t.Fatal("expected at least 2 smoke messages")
		}
		th.Messages[0].Content = "needle alpha"
		th.Messages[1].Content = "needle beta"
		app.notifyTimeline()

		tt := ui.NewTester(app.View, 1380, 860)
		app.openTimelineSearch(false)
		app.timelineSearchQuery.Set("needle")
		app.timelineSearchMatchIdx = 0
		app.notifyTimeline()
		app.notifyOverlay()
		tt.Frame()
		if !tt.HasText("1/2") {
			t.Fatalf("expected '1/2' match counter; texts=%v", tt.Texts())
		}

		app.timelineSearchMatchIdx = 1
		app.notifyTimeline()
		app.notifyOverlay()
		tt.Frame()
		if !tt.HasText("2/2") {
			t.Fatalf("expected '2/2' match counter; texts=%v", tt.Texts())
		}

		app.timelineSearchQuery.Set("zzzz-no-such-match")
		app.notifyTimeline()
		app.notifyOverlay()
		tt.Frame()
		if !tt.HasText(app.msgs().TimelineSearchNoMatch()) {
			t.Fatalf("expected no-match indicator; texts=%v", tt.Texts())
		}
		assertZeroReactiveHygiene(t, tt, "p2-3-timeline-search-count")
	})

	t.Run("FilesTabScrollUnaffectedByUnrelatedVimAndOverlay", func(t *testing.T) {
		app := New(Options{Headless: true, InitialLocale: "en-US"})
		defer app.Close()

		app.rightPanelOpen = true
		app.rightTab = rightTabFiles
		app.notifyShell()
		app.notifyDiff()

		tt := ui.NewTester(app.View, 1380, 860)
		beforeRect, ok := tt.Find(app.diffFiles[0].Path)
		if !ok {
			t.Fatalf("expected first diff file visible in Files tab")
		}
		app.showToast("ping", false)
		app.notifyVim()
		tt.Frame()
		afterRect, ok := tt.Find(app.diffFiles[0].Path)
		if !ok || math.Abs(float64(beforeRect.Y-afterRect.Y)) > 0.5 {
			t.Fatalf("expected Files tab stable across Toast+Vim: before=%+v after=%+v", beforeRect, afterRect)
		}
		assertZeroReactiveHygiene(t, tt, "p2-5-files-tab-isolation")
	})
}

var _ = fmt.Sprintf
