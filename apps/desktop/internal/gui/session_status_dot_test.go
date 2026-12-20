package gui

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type statusDotPipeStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	br  *bufio.Reader
	wmu sync.Mutex
}

func newStatusDotPipeStream(r *io.PipeReader, w *io.PipeWriter) *statusDotPipeStream {
	return &statusDotPipeStream{r: r, w: w, br: bufio.NewReader(r)}
}

func (s *statusDotPipeStream) ReadFrame(_ context.Context) ([]byte, error) {
	return s.br.ReadBytes('\n')
}

func (s *statusDotPipeStream) WriteFrame(_ context.Context, payload []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.w.Write(append(payload, '\n'))
	return err
}

func (s *statusDotPipeStream) Close() error {
	_ = s.w.Close()
	return s.r.Close()
}

func (s *statusDotPipeStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

type statusDotMockDaemon struct {
	mu        sync.Mutex
	hostID    string
	hostName  string
	projects  []protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	sessions  []protocol.Session
	approvals map[string][]protocol.ApprovalRequest

	seq           atomic.Uint64
	pushMu        sync.Mutex
	activeSrv     *statusDotPipeStream
	setStateCalls []protocol.SetSessionStateParams
}

func newStatusDotMockDaemon() *statusDotMockDaemon {
	d := &statusDotMockDaemon{
		hostID:    "host-dot",
		hostName:  "dotbox",
		worktrees: make(map[string][]protocol.WorktreeInfo),
		approvals: make(map[string][]protocol.ApprovalRequest),
	}
	d.seq.Store(1)
	return d
}

func (d *statusDotMockDaemon) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *statusDotMockDaemon) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := newStatusDotPipeStream(s2cR, c2sW)
	srv := newStatusDotPipeStream(c2sR, s2cW)
	go d.serve(srv)
	return cli, nil
}

func (d *statusDotMockDaemon) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) {
	d.pushMu.Lock()
	defer d.pushMu.Unlock()
	d.mu.Lock()
	srv := d.activeSrv
	d.mu.Unlock()
	if srv == nil {
		return
	}
	nextSeq := d.seq.Add(1)
	ev, err := protocol.NewEventEnvelope(nextSeq, nextSeq, sessionID, turnID, time.Now().UTC(), typ, payload)
	if err != nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, *ev)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (d *statusDotMockDaemon) setStateCallCount(sessionID string, unread bool) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.setStateCalls {
		if c.SessionID == sessionID && c.Unread != nil && *c.Unread == unread {
			n++
		}
	}
	return n
}

func (d *statusDotMockDaemon) serve(st *statusDotPipeStream) {
	defer st.Close()
	for {
		raw, err := st.ReadFrame(context.Background())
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
		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-dot",
				HostID:        d.hostID,
				HostName:      d.hostName,
				CurrentSeq:    d.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: d.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			d.mu.Lock()
			d.activeSrv = st
			d.mu.Unlock()
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			d.mu.Lock()
			out := append([]protocol.Project(nil), d.projects...)
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			out := append([]protocol.WorktreeInfo(nil), d.worktrees[p.ProjectID]...)
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodSessionList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			var out []protocol.Session
			for _, sess := range d.sessions {
				if p.ProjectID == "" || sess.ProjectID == p.ProjectID {
					out = append(out, sess)
				}
			}
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodApprovalList:
			d.mu.Lock()
			var out []protocol.ApprovalRequest
			for _, list := range d.approvals {
				out = append(out, list...)
			}
			d.mu.Unlock()
			sendOK(out)
		case protocol.MethodSessionSetState:
			var p protocol.SetSessionStateParams
			_ = json.Unmarshal(req.Params, &p)
			d.mu.Lock()
			d.setStateCalls = append(d.setStateCalls, p)
			var updated protocol.Session
			for i := range d.sessions {
				if d.sessions[i].ID == p.SessionID {
					if p.Unread != nil {
						d.sessions[i].Unread = *p.Unread
					}
					if p.Muted != nil {
						d.sessions[i].Muted = *p.Muted
					}
					updated = d.sessions[i]
					break
				}
			}
			d.mu.Unlock()
			sendOK(updated)
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func connectStatusDotPool(t *testing.T, srv *statusDotMockDaemon) *client.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	t.Cleanup(func() { _ = pool.Close() })

	if err := pool.AddHost(protocol.HostInfo{
		ID:            srv.hostID,
		Name:          srv.hostName,
		Mode:          protocol.TransportLocal,
		Address:       "mock://" + srv.hostName,
		ZeroTelemetry: true,
	}, "tok-dot"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	projects, err := pool.ListProjects(ctx, srv.hostID)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	for _, proj := range projects {
		_, _ = pool.ListWorktrees(ctx, srv.hostID, proj.ID)
		_, _ = pool.ListSessions(ctx, srv.hostID, proj.ID, false)
	}
	_, _ = pool.ListApprovals(ctx, srv.hostID, "")
	return pool
}

func waitForStatusDotCondition(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	tt.Frame()
	if !pred() {
		t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
	}
}

func rectStrictlyInside(inner, outer ui.Rect) bool {
	return inner.W > 0 && inner.H > 0 &&
		inner.X >= outer.X-0.5 &&
		inner.Y >= outer.Y-0.5 &&
		inner.X+inner.W <= outer.X+outer.W+0.5 &&
		inner.Y+inner.H <= outer.Y+outer.H+0.5
}

func countExactTexts(texts []string, want string) int {
	n := 0
	for _, s := range texts {
		if s == want {
			n++
		}
	}
	return n
}

func assertPixelMatchesColor(t *testing.T, tt *ui.Tester, rect ui.Rect, want style.Color, desc string) {
	t.Helper()
	img := tt.Image()
	cx := int(rect.X + rect.W/2)
	cy := int(rect.Y + rect.H/2)
	got := img.RGBAAt(cx, cy)
	exp := want.SRGB()
	absDiff := func(a, b uint8) int {
		if a >= b {
			return int(a - b)
		}
		return int(b - a)
	}
	if absDiff(got.R, exp.R) > 3 || absDiff(got.G, exp.G) > 3 || absDiff(got.B, exp.B) > 3 {
		t.Fatalf("%s center pixel (%d,%d) = rgba(%d,%d,%d,%d), want ~rgb(%d,%d,%d)",
			desc, cx, cy, got.R, got.G, got.B, got.A, exp.R, exp.G, exp.B)
	}
}

func statusDotSlotHint(slot int) string {
	if runtime.GOOS == "darwin" {
		return fmt.Sprintf("⌘%d", slot)
	}
	return fmt.Sprintf("Ctrl+%d", slot)
}

func TestDesktopSessionCardStatusDotsAllStatesLayoutsAndBilingual(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	locales := []struct {
		locale          string
		needsInputLabel string
		workingLabel    string
		unreadLabel     string
	}{
		{
			locale:          "en-US",
			needsInputLabel: "Needs input",
			workingLabel:    "Working",
			unreadLabel:     "Completed (unread)",
		},
		{
			locale:          "zh-CN",
			needsInputLabel: "待输入",
			workingLabel:    "工作中",
			unreadLabel:     "完成未读",
		},
	}

	viewModes := []struct {
		name string
		view client.SidebarGroupMode
	}{
		{name: "projects-2line", view: client.SidebarGroupProjects},
		{name: "recent-3line", view: client.SidebarGroupRecent},
	}

	for _, lc := range locales {
		for _, vm := range viewModes {
			t.Run(lc.locale+"/"+vm.name, func(t *testing.T) {
				app := New(Options{Headless: true, InitialLocale: lc.locale})
				defer app.Close()

				thNeeds := &threadItem{
					ID:          "sess-needs",
					ProjectID:   "proj-dot",
					ProjectName: "alpha",
					BranchName:  "br-needs",
					Title:       "Needs Input Card",
					Age:         "1m",
					CreatedAt:   now.Add(-4 * time.Minute),
					UpdatedAt:   now.Add(-1 * time.Minute),
					Harness:     protocol.HarnessCodex,
					Status:      protocol.SessionWaitingApproval,
					PendingApproval: &protocol.ApprovalRequest{
						ApprovalID: "appr-dot-1",
						SessionID:  "sess-needs",
						Kind:       protocol.ApprovalCommand,
						Command:    "go test ./...",
					},
					Unread: true, // Needs input takes priority over completed-unread.
				}
				thWorking := &threadItem{
					ID:          "sess-working",
					ProjectID:   "proj-dot",
					ProjectName: "alpha",
					BranchName:  "br-working",
					Title:       "Working Card",
					Age:         "2m",
					CreatedAt:   now.Add(-3 * time.Minute),
					UpdatedAt:   now.Add(-2 * time.Minute),
					Harness:     protocol.HarnessOMP,
					Status:      protocol.SessionRunning,
					Unread:      true, // Working takes priority over completed-unread.
				}
				thUnread := &threadItem{
					ID:          "sess-unread",
					ProjectID:   "proj-dot",
					ProjectName: "alpha",
					BranchName:  "br-unread",
					Title:       "Completed Unread Card",
					Age:         "3m",
					CreatedAt:   now.Add(-2 * time.Minute),
					UpdatedAt:   now.Add(-3 * time.Minute),
					Harness:     protocol.HarnessOpenCode,
					Status:      protocol.SessionIdle,
					Unread:      true,
				}
				thRead := &threadItem{
					ID:          "sess-read",
					ProjectID:   "proj-dot",
					ProjectName: "alpha",
					BranchName:  "br-read",
					Title:       "Completed Read Card",
					Age:         "4m",
					CreatedAt:   now.Add(-1 * time.Minute),
					UpdatedAt:   now.Add(-4 * time.Minute),
					Harness:     protocol.HarnessAntigravity,
					Status:      protocol.SessionIdle,
					Unread:      false,
				}
				thErrorUnread := &threadItem{
					ID:          "sess-err",
					ProjectID:   "proj-dot",
					ProjectName: "alpha",
					BranchName:  "br-err",
					Title:       "Errored Card",
					Age:         "5m",
					CreatedAt:   now.Add(-5 * time.Minute),
					UpdatedAt:   now.Add(-5 * time.Minute),
					Harness:     protocol.HarnessCodex,
					Status:      protocol.SessionError,
					Unread:      true, // Error must never display completed-unread dot.
				}

				app.projects = []*projectGroup{{
					ID:          "proj-dot",
					HostID:      "host-local",
					Name:        "alpha",
					HostCapsule: "local",
					Threads:     []*threadItem{thNeeds, thWorking, thUnread, thRead, thErrorUnread},
				}}
				app.sidebarView = string(vm.view)
				app.sidebarSort = string(client.SidebarSortUpdated)
				app.activeThreadID = thRead.ID
				app.rebuildFlatThreads()
				app.notifySidebar()
				app.notifyShell()

				tt := ui.NewTester(app.View, 1380, 900)
				tt.Frame()

				// Verify Working and Needs Input cards render a 22x22 multi-color mascot indicator
				// inline on the title row with the harness badge overlapped cleanly on its lower-right
				// side, zero left column gutter, and zero unread red badge.
				spec := app.currentTheme()
				expectMascot := func(title string, slot int, branch, harnessLabel, wantLabel string) (ui.AccessInfo, ui.Rect) {
					t.Helper()
					card, ok := tt.AccessByRole(ui.RoleButton, title)
					if !ok || card.Bounds.W <= 0 || card.Bounds.H <= 0 {
						t.Fatalf("missing card button %q; access=%+v", title, tt.AccessAll())
					}
					wantCount := 1
					if wantLabel == lc.workingLabel && app.msgs().SidebarBadgeWorking() == wantLabel {
						// When mascot status label and animated working badge share the same localized text (en-US "Working"), both appear in Texts().
						wantCount = 2
					}
					if cnt := countExactTexts(tt.Texts(), wantLabel); cnt != wantCount {
						t.Fatalf("card %q expected %d %q status label(s) in tree, got %d; texts=%v", title, wantCount, wantLabel, cnt, tt.Texts())
					}
					leadRect, okLead := tt.Find(statusDotSlotHint(slot))
					if !okLead || !rectStrictlyInside(leadRect, card.Bounds) {
						t.Fatalf("card %q missing title-line leading badge %q inside %+v", title, statusDotSlotHint(slot), card.Bounds)
					}
					mascotRect, okMascot := tt.Find(wantLabel)
					if !okMascot || !rectStrictlyInside(mascotRect, card.Bounds) {
						t.Fatalf("card %q missing mascot labeled %q inside %+v; got ok=%v rect=%+v", title, wantLabel, card.Bounds, okMascot, mascotRect)
					}
					// In en-US 3-line Recent cards, Line 1's right-aligned "Working" badge text precedes
					// Line 2's same-labeled mascot in tree order, so tt.Find("Working") hits the text badge first.
					if mascotRect.W != sidebarMascotSize || mascotRect.H != sidebarMascotSize {
						if wantCount == 2 && vm.view == client.SidebarGroupRecent {
							mascotRect = ui.Rect{
								X: leadRect.X - Space1 - sidebarMascotCompositeWidth(1, false),
								Y: leadRect.Y + (leadRect.H-sidebarMascotSize)/2,
								W: sidebarMascotSize,
								H: sidebarMascotSize,
							}
						} else {
							t.Fatalf("card %q mascot size = %.1fx%.1f, want %.0fx%.0f", title, mascotRect.W, mascotRect.H, sidebarMascotSize, sidebarMascotSize)
						}
					}
					if unreadR, hasUnread := tt.Find(lc.unreadLabel); hasUnread && rectStrictlyInside(unreadR, card.Bounds) {
						t.Fatalf("card %q must NOT render unread red badge alongside mascot, found %+v", title, unreadR)
					}
					// Mascot aligns vertically with the title row rather than occupying a separate card-left column.
					mascotMidY := mascotRect.Y + mascotRect.H/2
					leadMidY := leadRect.Y + leadRect.H/2
					if diff := mascotMidY - leadMidY; diff < -3.0 || diff > 3.0 {
						t.Fatalf("card %q mascot not aligned with title row: mascotMidY=%.2f leadMidY=%.2f", title, mascotMidY, leadMidY)
					}
					// Verify harness logo overlaps the lower-right side of the mascot and both remain strictly inside the card.
					harnessRect, foundHarness := tt.Find(harnessLabel)
					if !foundHarness || !rectStrictlyInside(harnessRect, card.Bounds) {
						t.Fatalf("card %q missing overlapped harness logo %q inside %+v; got ok=%v rect=%+v", title, harnessLabel, card.Bounds, foundHarness, harnessRect)
					}
					if !(harnessRect.X > mascotRect.X && harnessRect.X < mascotRect.X+mascotRect.W && harnessRect.X+harnessRect.W > mascotRect.X+mascotRect.W) {
						t.Fatalf("card %q expected harness logo overlapped on mascot's right edge: mascot=%+v harness=%+v", title, mascotRect, harnessRect)
					}
					if !(harnessRect.Y > mascotRect.Y && harnessRect.Y+harnessRect.H <= mascotRect.Y+mascotRect.H+1) {
						t.Fatalf("card %q expected harness logo positioned at mascot's lower-right: mascot=%+v harness=%+v", title, mascotRect, harnessRect)
					}
					wantLeadX := mascotRect.X + sidebarMascotCompositeWidth(1, false) + Space1
					if diff := leadRect.X - wantLeadX; diff < -1.0 || diff > 1.0 {
						t.Fatalf("card %q expected title-line badge immediately right of composite mascot+harness (X=%.1f), got %.1f (mascot=%+v)",
							title, wantLeadX, leadRect.X, mascotRect)
					}
					branchRect, okBranch := tt.Find(branch)
					if !okBranch || !rectStrictlyInside(branchRect, card.Bounds) {
						t.Fatalf("card %q missing branch %q inside %+v", title, branch, card.Bounds)
					}
					if !(mascotRect.X+mascotRect.W <= branchRect.X) {
						t.Fatalf("card %q expected mascot strictly left of branch line: mascot=%+v branch=%+v", title, mascotRect, branchRect)
					}
					img := tt.Image()
					artRect := image.Rect(int(mascotRect.X), int(mascotRect.Y), int(mascotRect.X+mascotRect.W), int(mascotRect.Y+mascotRect.H))
					if distinct := countDistinctColorsInRect(img, artRect); distinct < 16 {
						t.Fatalf("card %q expected rich multi-color mascot artwork (>=16 distinct colors) in %v, got %d", title, artRect, distinct)
					}
					return card, leadRect
				}

				_, needsLeadRect := expectMascot("Needs Input Card", 1, "br-needs", "Codex", lc.needsInputLabel)
				_, workingLeadRect := expectMascot("Working Card", 2, "br-working", "OMP", lc.workingLabel)

				// Completed & read card must have ZERO mascot, ZERO unread badge, and remain flush-left.
				readCard, okRead := tt.AccessByRole(ui.RoleButton, "Completed Read Card")
				if !okRead {
					t.Fatal("missing Completed Read Card button")
				}
				for _, lbl := range []string{lc.needsInputLabel, lc.workingLabel, lc.unreadLabel} {
					if r, ok := tt.Find(lbl); ok && rectStrictlyInside(r, readCard.Bounds) {
						t.Fatalf("Completed Read Card must render NO status indicator, found %q at %+v", lbl, r)
					}
				}
				readLeadRect, okReadLead := tt.Find(statusDotSlotHint(4))
				if !okReadLead || !rectStrictlyInside(readLeadRect, readCard.Bounds) {
					t.Fatalf("missing Completed Read Card title-line leading badge %q", statusDotSlotHint(4))
				}
				// Title-line leading badge sits immediately to the right of the 15px left harness BrandLogo + Space1 gap.
				wantX := readCard.Bounds.X + Space2 + 15 + Space1
				if vm.view == client.SidebarGroupProjects {
					wantX = readCard.Bounds.X + sidebarTreeConnectorW + 15 + Space1
				}
				if readLeadRect.X != wantX {
					t.Fatalf("expected Completed Read Card title line flush-left at X=%.1f, got %.1f", wantX, readLeadRect.X)
				}
				if !(readLeadRect.X < needsLeadRect.X) || !(readLeadRect.X < workingLeadRect.X) {
					t.Fatalf("expected completed-read content flush left (X=%.1f) compared to mascot cards (needs=%.1f working=%.1f)",
						readLeadRect.X, needsLeadRect.X, workingLeadRect.X)
				}

				// Completed Unread card must have NO left mascot/gutter (100% flush-left identical to Completed Read),
				// and render a 9x9 WeChat-style red unread badge at the top-right of the harness icon.
				unreadCard, okUnread := tt.AccessByRole(ui.RoleButton, "Completed Unread Card")
				if !okUnread {
					t.Fatal("missing Completed Unread Card button")
				}
				for _, lbl := range []string{lc.needsInputLabel, lc.workingLabel} {
					if r, ok := tt.Find(lbl); ok && rectStrictlyInside(r, unreadCard.Bounds) {
						t.Fatalf("Completed Unread Card must NOT render mascot %q, found %+v", lbl, r)
					}
				}
				unreadLeadRect, okUnreadLead := tt.Find(statusDotSlotHint(3))
				if !okUnreadLead || !rectStrictlyInside(unreadLeadRect, unreadCard.Bounds) {
					t.Fatalf("missing Completed Unread Card title-line leading badge %q", statusDotSlotHint(3))
				}
				if unreadLeadRect.X != readLeadRect.X {
					t.Fatalf("Completed Unread Card must be 100%% flush-left identical to Completed Read Card: unreadX=%.1f readX=%.1f",
						unreadLeadRect.X, readLeadRect.X)
				}
				if cnt := countExactTexts(tt.Texts(), lc.unreadLabel); cnt != 1 {
					t.Fatalf("expected exactly 1 %q unread badge in tree, got %d; texts=%v", lc.unreadLabel, cnt, tt.Texts())
				}
				unreadBadgeRect, okUnreadBadge := tt.Find(lc.unreadLabel)
				if !okUnreadBadge || !rectStrictlyInside(unreadBadgeRect, unreadCard.Bounds) {
					t.Fatalf("Completed Unread Card missing unread badge %q inside %+v; got ok=%v rect=%+v", lc.unreadLabel, unreadCard.Bounds, okUnreadBadge, unreadBadgeRect)
				}
				if unreadBadgeRect.W != sidebarUnreadBadgeSize || unreadBadgeRect.H != sidebarUnreadBadgeSize {
					t.Fatalf("Completed Unread Card badge size = %.1fx%.1f, want %.0fx%.0f",
						unreadBadgeRect.W, unreadBadgeRect.H, sidebarUnreadBadgeSize, sidebarUnreadBadgeSize)
				}
				// Verify badge sits at top-right of the 15x15 harness icon (which ends Space1 left of unreadLeadRect).
				harnessRightX := unreadLeadRect.X - Space1
				harnessLeftX := harnessRightX - 15
				if !(unreadBadgeRect.X >= harnessLeftX && unreadBadgeRect.X < harnessRightX) {
					t.Fatalf("unread badge X=%.1f not anchored on top-right of harness icon [%.1f..%.1f]; badge=%+v",
						unreadBadgeRect.X, harnessLeftX, harnessRightX, unreadBadgeRect)
				}
				if !(unreadBadgeRect.X+unreadBadgeRect.W <= unreadLeadRect.X) {
					t.Fatalf("unread badge overlaps shortcut badge: badge=%+v lead=%+v", unreadBadgeRect, unreadLeadRect)
				}
				if !(unreadBadgeRect.Y <= unreadLeadRect.Y+2) {
					t.Fatalf("unread badge should sit at top-right of harness icon: badge=%+v lead=%+v", unreadBadgeRect, unreadLeadRect)
				}
				assertPixelMatchesColor(t, tt, unreadBadgeRect, spec.Tokens.StatusFailed, "Completed Unread Card/"+lc.unreadLabel)

				// Errored session with Unread=true must NOT render a completed-unread red badge or mascot.
				errCard, okErr := tt.AccessByRole(ui.RoleButton, "Errored Card")
				if !okErr {
					t.Fatal("missing Errored Card button")
				}
				if got := countExactTexts(tt.Texts(), lc.unreadLabel); got != 1 {
					t.Fatalf("expected only 1 %q badge (Errored Card must not show completed-unread badge), got %d", lc.unreadLabel, got)
				}
				errLeadRect, okErrLead := tt.Find(statusDotSlotHint(5))
				if !okErrLead || !rectStrictlyInside(errLeadRect, errCard.Bounds) {
					t.Fatalf("missing Errored Card title-line leading badge %q", statusDotSlotHint(5))
				}
				if errLeadRect.X != readLeadRect.X {
					t.Fatalf("expected Errored Card without status indicator flush-left with Completed Read Card: errX=%.1f readX=%.1f (errCard=%+v)",
						errLeadRect.X, readLeadRect.X, errCard.Bounds)
				}

				// Pixel round-trip check: toggling Completed Read Card Unread false -> true -> false
				// must NEVER shift title/shortcut X coordinates and must restore exact bounds & 0 pixel diff!
				beforeImg := tt.Image()
				thRead.Unread = true
				app.notifySidebar()
				tt.Frame()
				if got := countExactTexts(tt.Texts(), lc.unreadLabel); got != 2 {
					t.Fatalf("expected 2 %q badges after marking Completed Read Card unread, got %d", lc.unreadLabel, got)
				}
				toggledLeadRect, _ := tt.Find(statusDotSlotHint(4))
				if toggledLeadRect.X != readLeadRect.X {
					t.Fatalf("expected Completed Read Card title line X unchanged when unread badge appears: before=%.1f after=%.1f",
						readLeadRect.X, toggledLeadRect.X)
				}
				// Verify red badge center pixel inside Completed Read Card at the same relative offset as Completed Unread Card.
				expectedToggledBadge := ui.Rect{
					X: readLeadRect.X + (unreadBadgeRect.X - unreadLeadRect.X),
					Y: readLeadRect.Y + (unreadBadgeRect.Y - unreadLeadRect.Y),
					W: sidebarUnreadBadgeSize,
					H: sidebarUnreadBadgeSize,
				}
				assertPixelMatchesColor(t, tt, expectedToggledBadge, spec.Tokens.StatusFailed, "Completed Read Card toggled unread")

				thRead.Unread = false
				app.notifySidebar()
				tt.Frame()
				if got := countExactTexts(tt.Texts(), lc.unreadLabel); got != 1 {
					t.Fatalf("expected badge removed after clearing unread (count=1), got %d", got)
				}
				afterLeadRect, _ := tt.Find(statusDotSlotHint(4))
				if afterLeadRect != readLeadRect {
					t.Fatalf("content bounds drifted after unread round-trip: before=%+v after=%+v", readLeadRect, afterLeadRect)
				}
				afterImg := tt.Image()
				x0 := max(0, int(readCard.Bounds.X))
				y0 := max(0, int(readCard.Bounds.Y))
				x1 := min(beforeImg.Bounds().Max.X, int(readCard.Bounds.X+readCard.Bounds.W))
				y1 := min(beforeImg.Bounds().Max.Y, int(readCard.Bounds.Y+readCard.Bounds.H))
				diffPixels := 0
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						if beforeImg.RGBAAt(x, y) != afterImg.RGBAAt(x, y) {
							diffPixels++
						}
					}
				}
				if diffPixels != 0 {
					t.Fatalf("expected 0 pixel diff on Completed Read Card after unread round-trip, got %d changed pixels", diffPixels)
				}

				// Zero reactive hygiene violations.
				if u := tt.Untracked(); len(u) > 0 {
					t.Errorf("untracked signal reads: %v", u)
				}
				if w := tt.OwnedWrites(); len(w) > 0 {
					t.Errorf("owned-scope signal writes: %v", w)
				}
				if se := tt.StaticEffects(); len(se) > 0 {
					t.Errorf("static effects: %v", se)
				}
				if sw := tt.StoreWrites(); len(sw) > 0 {
					t.Errorf("outside store writes: %v", sw)
				}
			})
		}
	}
}

func TestDesktopSettledCompactRowLeftStatusDot(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	app.sidebarView = string(client.SidebarGroupAttention)
	pg := &projectGroup{
		ID:          "proj-settled",
		HostID:      "host-local",
		Name:        "settled-lab",
		HostCapsule: "local",
	}
	now := time.Now().UTC()
	for i := 0; i < sidebarMainSettledLimit+2; i++ {
		pg.Threads = append(pg.Threads, &threadItem{
			ID:          fmt.Sprintf("sess-st-%02d", i),
			ProjectID:   pg.ID,
			ProjectName: pg.Name,
			Title:       fmt.Sprintf("Settled Item %02d", i),
			Harness:     protocol.HarnessCodex,
			Status:      protocol.SessionIdle,
			Age:         "2h",
			CreatedAt:   now.Add(-time.Duration(i+1) * time.Minute),
			UpdatedAt:   now.Add(-time.Duration(i+1) * time.Minute),
		})
	}
	readOverflow := pg.Threads[len(pg.Threads)-2]
	readOverflow.Title = "Settled Read Overflow"
	readOverflow.ProjectName = "readproj"
	readOverflow.Unread = false

	unreadOverflow := pg.Threads[len(pg.Threads)-1]
	unreadOverflow.Title = "Settled Unread Overflow"
	unreadOverflow.ProjectName = "unreadproj"
	unreadOverflow.Unread = true

	app.projects = []*projectGroup{pg}
	app.activeThreadID = pg.Threads[0].ID
	app.rebuildFlatThreads()
	app.notifySidebar()
	app.notifyShell()

	tt := ui.NewTester(app.View, 1380, 860)
	if err := tt.Click("Settled"); err != nil {
		t.Fatalf("click Settled drawer toggle: %v", err)
	}
	tt.Frame()

	readRow, okRead := tt.AccessByRole(ui.RoleButton, "Settled Read Overflow")
	if !okRead {
		t.Fatalf("missing Settled Read Overflow row; texts=%v", tt.Texts())
	}
	unreadRow, okUnread := tt.AccessByRole(ui.RoleButton, "Settled Unread Overflow")
	if !okUnread {
		t.Fatalf("missing Settled Unread Overflow row; texts=%v", tt.Texts())
	}

	if cnt := countExactTexts(tt.Texts(), "Completed (unread)"); cnt != 1 {
		t.Fatalf("expected exactly 1 Completed (unread) badge in Settled drawer, got %d; texts=%v", cnt, tt.Texts())
	}
	badgeRect, foundBadge := tt.Find("Completed (unread)")
	if !foundBadge || !rectStrictlyInside(badgeRect, unreadRow.Bounds) {
		t.Fatalf("Settled Unread Overflow missing Completed (unread) badge inside %+v; got ok=%v rect=%+v", unreadRow.Bounds, foundBadge, badgeRect)
	}
	if rectStrictlyInside(badgeRect, readRow.Bounds) {
		t.Fatalf("Settled Read Overflow must have NO unread badge")
	}
	if badgeRect.W != sidebarUnreadBadgeCompactSize || badgeRect.H != sidebarUnreadBadgeCompactSize {
		t.Fatalf("settled compact unread badge size = %.1fx%.1f, want %.0fx%.0f",
			badgeRect.W, badgeRect.H, sidebarUnreadBadgeCompactSize, sidebarUnreadBadgeCompactSize)
	}
	assertPixelMatchesColor(t, tt, badgeRect, app.currentTheme().Tokens.StatusFailed, "Settled Unread Overflow red badge")
	readBadgeRect, okReadBadge := tt.Find("RE")
	if !okReadBadge || !rectStrictlyInside(readBadgeRect, readRow.Bounds) {
		t.Fatalf("missing leading project badge 'RE' inside Settled Read Overflow row %+v", readRow.Bounds)
	}
	unreadBadgeRect, okUnreadBadge := tt.Find("UN")
	if !okUnreadBadge || !rectStrictlyInside(unreadBadgeRect, unreadRow.Bounds) {
		t.Fatalf("missing leading project badge 'UN' inside Settled Unread Overflow row %+v", unreadRow.Bounds)
	}
	// Settled unread row has zero left dot so leading project badge X stays 100% flush-left aligned with read row.
	if readBadgeRect.X != unreadBadgeRect.X {
		t.Fatalf("expected read and unread settled rows flush-left aligned: readX=%.1f unreadX=%.1f",
			readBadgeRect.X, unreadBadgeRect.X)
	}
	// Red unread badge sits on the top-right of the 13px harness icon immediately to the right of the project badge
	// and stays strictly clear of the title text (which begins Space1 to the right of the harness icon).
	settledHarnessLeft := unreadBadgeRect.X + unreadBadgeRect.W + Space1
	settledHarnessRight := settledHarnessLeft + 13
	if !(badgeRect.X >= settledHarnessLeft && badgeRect.X < settledHarnessRight) {
		t.Fatalf("expected settled unread badge at top-right of 13px harness icon [%.1f..%.1f], got %+v",
			settledHarnessLeft, settledHarnessRight, badgeRect)
	}
	if !(badgeRect.X+badgeRect.W <= settledHarnessRight+Space1) {
		t.Fatalf("expected settled unread badge not to intrude into title text (starts at %.1f): badge=%+v",
			settledHarnessRight+Space1, badgeRect)
	}
}

func TestDesktopCompletionAutoUnreadAndWindowFocusLifecycle(t *testing.T) {
	now := time.Now().UTC()
	srv := newStatusDotMockDaemon()
	srv.projects = []protocol.Project{
		{ID: "proj-life", HostID: srv.hostID, Name: "lifecycle", RootPath: "/ws/lifecycle", DefaultBranch: "main"},
	}
	srv.worktrees["proj-life"] = []protocol.WorktreeInfo{
		{ID: "wt-main", ProjectID: "proj-life", Name: "main", Path: "/ws/lifecycle", Branch: "main", IsMain: true},
	}
	srv.sessions = []protocol.Session{
		{
			ID:         "sess-active",
			ProjectID:  "proj-life",
			HostID:     srv.hostID,
			WorktreeID: "wt-main",
			Title:      "Active Thread",
			Harness:    protocol.HarnessCodex,
			Status:     protocol.SessionIdle,
			CreatedAt:  now.Add(-10 * time.Minute),
			UpdatedAt:  now.Add(-1 * time.Minute),
		},
		{
			ID:         "sess-bg",
			ProjectID:  "proj-life",
			HostID:     srv.hostID,
			WorktreeID: "wt-main",
			Title:      "Background Thread",
			Harness:    protocol.HarnessOMP,
			Status:     protocol.SessionIdle,
			CreatedAt:  now.Add(-15 * time.Minute),
			UpdatedAt:  now.Add(-2 * time.Minute),
		},
	}

	pool := connectStatusDotPool(t, srv)
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Active Thread") && tt.HasText("Background Thread")
	}, "mock sessions hydrated")

	// Ensure sess-active is the active thread.
	activeTh := app.findThread(srv.hostID, "sess-active")
	bgTh := app.findThread(srv.hostID, "sess-bg")
	if activeTh == nil || bgTh == nil {
		t.Fatalf("expected both active and background threads hydrated")
	}
	app.selectActiveThread(activeTh)
	tt.Frame()

	dotForTitle := func(title string) (string, bool) {
		card, ok := tt.AccessByRole(ui.RoleButton, title)
		if !ok {
			return "", false
		}
		for _, lbl := range []string{"Needs input", "Working", "Completed (unread)"} {
			r, okDot := tt.Find(lbl)
			if !okDot || !rectStrictlyInside(r, card.Bounds) {
				continue
			}
			switch lbl {
			case "Needs input", "Working":
				if r.W == sidebarMascotSize && r.H == sidebarMascotSize {
					return lbl, true
				}
			case "Completed (unread)":
				if r.W == sidebarUnreadBadgeSize && r.H == sidebarUnreadBadgeSize {
					return lbl, true
				}
			}
		}
		return "", false
	}

	// 1. Background thread runs -> shows Working dot -> completes (end_turn) -> stays Unread=true with Completed (unread) dot.
	srv.pushEvent("sess-bg", "turn-bg-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-bg-1",
		Harness: protocol.HarnessOMP,
		Prompt:  "run background job",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		lbl, ok := dotForTitle("Background Thread")
		return ok && lbl == "Working"
	}, "background thread running dot")

	srv.pushEvent("sess-bg", "turn-bg-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-bg-1",
		StopReason: "end_turn",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		lbl, ok := dotForTitle("Background Thread")
		return ok && lbl == "Completed (unread)"
	}, "background thread completed-unread dot")

	if th := app.findThread(srv.hostID, "sess-bg"); th == nil || !th.Unread {
		t.Fatalf("expected background thread Unread=true after normal completion")
	}
	if got := srv.setStateCallCount("sess-bg", false); got != 0 {
		t.Fatalf("background completion must not auto-mark read, got %d set_state(unread=false) calls", got)
	}

	// Clicking the background thread card arms the 1s read-dwell clear (preserving Unread immediately < 1s)
	// and clears Unread=false + persists to daemon once dwell completes.
	bgCard, okBG := tt.AccessByRole(ui.RoleButton, "Background Thread")
	if !okBG {
		t.Fatal("missing Background Thread card")
	}
	tt.ClickAt(ui.Point{X: bgCard.Bounds.X + bgCard.Bounds.W/2, Y: bgCard.Bounds.Y + bgCard.Bounds.H/2})
	tt.Frame()
	if lbl, hasDot := dotForTitle("Background Thread"); !hasDot || lbl != "Completed (unread)" {
		t.Fatalf("expected unread dot preserved before 1s dwell elapses, got hasDot=%v lbl=%q", hasDot, lbl)
	}
	app.FlushUnreadDwellForTest()
	tt.Frame()
	if lbl, hasDot := dotForTitle("Background Thread"); hasDot {
		t.Fatalf("expected dot removed after 1s dwell on selected background thread, still got %q", lbl)
	}
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return srv.setStateCallCount("sess-bg", false) >= 1
	}, "set_state(unread=false) persisted for clicked background thread")

	// Switch back to sess-active for active-thread focus tests.
	app.selectActiveThread(app.findThread(srv.hostID, "sess-active"))
	tt.Frame()

	// 2. Active focused thread completes (end_turn) -> auto-clears Unread=false immediately (no dot) and persists to daemon.
	srv.pushEvent("sess-active", "turn-act-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-act-1",
		Harness: protocol.HarnessCodex,
		Prompt:  "active focused job",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		lbl, ok := dotForTitle("Active Thread")
		return ok && lbl == "Working"
	}, "active focused thread working dot")

	srv.pushEvent("sess-active", "turn-act-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-act-1",
		StopReason: "end_turn",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		th := app.findThread(srv.hostID, "sess-active")
		return th != nil && th.Status == protocol.SessionIdle && srv.setStateCallCount("sess-active", false) >= 1
	}, "active focused thread auto-read completion")
	tt.Frame()
	if th := app.findThread(srv.hostID, "sess-active"); th == nil || th.Unread {
		t.Fatalf("expected active focused thread auto-cleared Unread=false, got %+v", th)
	}
	if lbl, hasDot := dotForTitle("Active Thread"); hasDot {
		t.Fatalf("active focused thread must not display completed-unread dot, got %q", lbl)
	}

	// 3. Active BLURRED thread completes (end_turn) -> preserves Unread=true & renders Completed (unread) dot until refocus!
	prevClearCount := srv.setStateCallCount("sess-active", false)
	app.SetHeadlessWindowBlurredForTest(true)

	srv.pushEvent("sess-active", "turn-act-2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-act-2",
		Harness: protocol.HarnessCodex,
		Prompt:  "active blurred job",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		lbl, ok := dotForTitle("Active Thread")
		return ok && lbl == "Working"
	}, "active blurred thread working dot")

	srv.pushEvent("sess-active", "turn-act-2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-act-2",
		StopReason: "end_turn",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		lbl, ok := dotForTitle("Active Thread")
		return ok && lbl == "Completed (unread)"
	}, "active blurred thread completed-unread dot")
	if th := app.findThread(srv.hostID, "sess-active"); th == nil || !th.Unread {
		t.Fatalf("expected blurred active thread to preserve Unread=true")
	}
	if got := srv.setStateCallCount("sess-active", false); got != prevClearCount {
		t.Fatalf("blurred active thread must not auto-clear unread before refocus: got %d want %d", got, prevClearCount)
	}

	// Refocus window -> arms 1s dwell clear; clears auto-unread and persists unread=false once dwell elapses!
	app.SetHeadlessWindowBlurredForTest(false)
	tt.Frame()
	if th := app.findThread(srv.hostID, "sess-active"); th == nil || !th.Unread {
		t.Fatalf("expected auto-unread preserved immediately on refocus before 1s dwell")
	}
	app.FlushUnreadDwellForTest()
	tt.Frame()
	if th := app.findThread(srv.hostID, "sess-active"); th == nil || th.Unread {
		t.Fatalf("expected refocus dwell to clear auto-unread on active thread")
	}
	if lbl, hasDot := dotForTitle("Active Thread"); hasDot {
		t.Fatalf("expected completed-unread dot removed after window refocus dwell, still got %q", lbl)
	}
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return srv.setStateCallCount("sess-active", false) >= prevClearCount+1
	}, "set_state(unread=false) persisted on window refocus")

	// 4. Manually marked unread active thread must NOT be wiped by blur -> refocus!
	if err := app.vim.Registry().Execute(vim.ActionSessionToggleUnread, nil); err != nil {
		t.Fatalf("Execute ActionSessionToggleUnread: %v", err)
	}
	tt.Frame()
	if lbl, ok := dotForTitle("Active Thread"); !ok || lbl != "Completed (unread)" {
		t.Fatalf("expected manual unread dot on Active Thread, got ok=%v lbl=%q", ok, lbl)
	}
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		return srv.setStateCallCount("sess-active", true) >= 1
	}, "manual set_state(unread=true) persisted")

	manualClearBefore := srv.setStateCallCount("sess-active", false)
	app.SetHeadlessWindowBlurredForTest(true)
	tt.Frame()
	app.SetHeadlessWindowBlurredForTest(false)
	tt.Frame()
	if th := app.findThread(srv.hostID, "sess-active"); th == nil || !th.Unread {
		t.Fatalf("window refocus must NEVER wipe manual Mark as Unread on active thread")
	}
	if lbl, ok := dotForTitle("Active Thread"); !ok || lbl != "Completed (unread)" {
		t.Fatalf("expected manual unread dot preserved after window refocus, got ok=%v lbl=%q", ok, lbl)
	}
	if got := srv.setStateCallCount("sess-active", false); got != manualClearBefore {
		t.Fatalf("window refocus must not persist unread=false for manually unread thread: got %d want %d", got, manualClearBefore)
	}

	// Clear manual unread for next check.
	if err := app.vim.Registry().Execute(vim.ActionSessionToggleUnread, nil); err != nil {
		t.Fatalf("clear manual unread: %v", err)
	}
	tt.Frame()

	// 5. Cancelled turn completion on background thread must NOT mark unread or show green dot.
	srv.pushEvent("sess-bg", "turn-bg-cancel", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-bg-cancel",
		Harness: protocol.HarnessOMP,
		Prompt:  "cancel me",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		lbl, ok := dotForTitle("Background Thread")
		return ok && lbl == "Working"
	}, "background thread running before cancel")

	srv.pushEvent("sess-bg", "turn-bg-cancel", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-bg-cancel",
		StopReason: "cancelled",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		th := app.findThread(srv.hostID, "sess-bg")
		return th != nil && th.Status == protocol.SessionIdle
	}, "background thread idle after cancel")
	tt.Frame()
	if th := app.findThread(srv.hostID, "sess-bg"); th == nil || th.Unread {
		t.Fatalf("cancelled turn must NOT mark background thread unread, got %+v", th)
	}
	if lbl, hasDot := dotForTitle("Background Thread"); hasDot {
		t.Fatalf("cancelled turn must NOT render completed-unread dot, got %q", lbl)
	}

	// 6. Error turn completion on background thread must NOT mark unread or show green dot.
	srv.pushEvent("sess-bg", "turn-bg-err", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-bg-err",
		Harness: protocol.HarnessOMP,
		Prompt:  "error me",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		lbl, ok := dotForTitle("Background Thread")
		return ok && lbl == "Working"
	}, "background thread running before error")

	srv.pushEvent("sess-bg", "turn-bg-err", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-bg-err",
		StopReason: "error",
	})
	waitForStatusDotCondition(t, tt, 3*time.Second, func() bool {
		th := app.findThread(srv.hostID, "sess-bg")
		return th != nil && th.Status == protocol.SessionError
	}, "background thread error status")
	tt.Frame()
	if th := app.findThread(srv.hostID, "sess-bg"); th == nil || th.Unread {
		t.Fatalf("error turn must NOT mark background thread unread, got %+v", th)
	}
	if lbl, hasDot := dotForTitle("Background Thread"); hasDot {
		t.Fatalf("error turn must NOT render completed-unread dot, got %q", lbl)
	}
}

func TestSessionStatusDotContrastAllBuiltinThemes(t *testing.T) {
	const minNonTextContrast = 3.0 // WCAG 2.1 SC 1.4.11 non-text graphical object contrast

	builtins := BuiltinThemes()
	if len(builtins) != 6 {
		t.Fatalf("expected 6 built-in themes, got %d", len(builtins))
	}

	for _, spec := range builtins {
		dots := []struct {
			name string
			col  style.Color
		}{
			{"StatusNeedsInput", spec.Tokens.StatusNeedsInput},
			{"StatusWorking", spec.Tokens.StatusWorking},
			{"StatusDone", spec.Tokens.StatusDone},
			{"StatusFailed", spec.Tokens.StatusFailed},
		}
		surfaces := []struct {
			name string
			bg   style.Color
		}{
			{"CardBg", spec.Tokens.CardBg},
			{"SidebarBg", spec.SidebarBg},
			{"SidebarHoverBg", spec.Tokens.SidebarHoverBg},
			{"SidebarSelectedBg", spec.Tokens.SidebarSelectedBg},
			{"InsetSidebarHoverBg", spec.Tokens.InsetSidebarHoverBg},
			{"InsetSidebarSelectedBg", spec.Tokens.InsetSidebarSelectedBg},
		}
		for _, dot := range dots {
			for _, surf := range surfaces {
				ratio := ContrastRatio(dot.col, surf.bg)
				t.Logf("theme %-11s %-16s on %-22s = %.2f:1", spec.Name, dot.name, surf.name, ratio)
				if ratio < minNonTextContrast {
					t.Errorf("theme %q %s on %s failed SC 1.4.11 non-text contrast: %.2f:1 < %.1f:1 (fg=%+v bg=%+v)",
						spec.Name, dot.name, surf.name, ratio, minNonTextContrast, dot.col, surf.bg)
				}
			}
		}
	}
}

func TestIsThreadRunningItemParityWithLayer1(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	if isThreadRunningItem(nil) || isThreadRunning(nil) || app.isThreadRunning(nil) {
		t.Fatal("nil threadItem must never report running")
	}

	cases := []struct {
		name        string
		th          *threadItem
		sess        protocol.Session
		tl          *client.SessionTimeline
		wantRunning bool
		wantDot     client.SessionCardStatusDot
	}{
		{
			name: "running_status",
			th: &threadItem{
				ID:     "sess-running",
				Status: protocol.SessionRunning,
			},
			sess:        protocol.Session{ID: "sess-running", Status: protocol.SessionRunning},
			wantRunning: true,
			wantDot:     client.SessionCardDotWorking,
		},
		{
			name: "idle_with_streaming_assistant_message",
			th: &threadItem{
				ID:     "sess-idle-stream-msg",
				Status: protocol.SessionIdle,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleUser, Content: "hi", Done: true},
					{ID: 2, Role: protocol.RoleAssistant, Content: "streaming...", Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-idle-stream-msg", Status: protocol.SessionIdle},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleUser, Content: "hi"},
					{ID: "m2", Role: protocol.RoleAssistant, Content: "streaming...", Streaming: true},
				},
			},
			wantRunning: true,
			wantDot:     client.SessionCardDotWorking,
		},
		{
			name: "idle_with_streaming_thought_even_when_done_true",
			th: &threadItem{
				ID:     "sess-idle-stream-thought",
				Status: protocol.SessionIdle,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleUser, Content: "think", Done: true},
					{ID: 2, Role: protocol.RoleAssistant, ThoughtText: "reasoning...", ThoughtStreaming: true, Done: true},
				},
			},
			sess: protocol.Session{ID: "sess-idle-stream-thought", Status: protocol.SessionIdle},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleUser, Content: "think"},
					{ID: "m2", Role: protocol.RoleAssistant, Streaming: false},
				},
				Thoughts: []client.ThoughtBlock{
					{ThoughtID: "t1", Content: "reasoning...", Completed: false},
				},
			},
			wantRunning: true,
			wantDot:     client.SessionCardDotWorking,
		},
		{
			name: "idle_with_streaming_assistant_before_steered_user_message",
			th: &threadItem{
				ID:     "sess-idle-stream-before-steer",
				Status: protocol.SessionIdle,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleAssistant, Content: "working...", Done: false},
					{ID: 2, Role: protocol.RoleUser, Content: "steer note", Steered: true, Done: true},
				},
			},
			sess: protocol.Session{ID: "sess-idle-stream-before-steer", Status: protocol.SessionIdle},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleAssistant, Content: "working...", Streaming: true},
					{ID: "m2", Role: protocol.RoleUser, Content: "steer note", Steered: true},
				},
			},
			wantRunning: true,
			wantDot:     client.SessionCardDotWorking,
		},
		{
			name: "idle_all_done_and_not_streaming",
			th: &threadItem{
				ID:     "sess-idle-done",
				Status: protocol.SessionIdle,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleUser, Content: "hi", Done: true},
					{ID: 2, Role: protocol.RoleAssistant, Content: "done", ThoughtStreaming: false, Done: true},
				},
			},
			sess: protocol.Session{ID: "sess-idle-done", Status: protocol.SessionIdle},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleUser, Content: "hi"},
					{ID: "m2", Role: protocol.RoleAssistant, Content: "done", Streaming: false},
				},
				Thoughts: []client.ThoughtBlock{
					{ThoughtID: "t1", Content: "finished", Completed: true},
				},
			},
			wantRunning: false,
			wantDot:     client.SessionCardDotNone,
		},
		{
			name: "idle_user_message_without_done_flag_not_running",
			th: &threadItem{
				ID:     "sess-idle-user-only",
				Status: protocol.SessionIdle,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleUser, Content: "optimistic prompt", Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-idle-user-only", Status: protocol.SessionIdle},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleUser, Content: "optimistic prompt"},
				},
			},
			wantRunning: false,
			wantDot:     client.SessionCardDotNone,
		},
		{
			name: "waiting_approval_overrides_stale_streaming_flags",
			th: &threadItem{
				ID:     "sess-waiting",
				Status: protocol.SessionWaitingApproval,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleAssistant, Content: "partial", ThoughtStreaming: true, Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-waiting", Status: protocol.SessionWaitingApproval},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleAssistant, Content: "partial", Streaming: true},
				},
				Thoughts: []client.ThoughtBlock{
					{ThoughtID: "t1", Completed: false},
				},
			},
			wantRunning: false,
			wantDot:     client.SessionCardDotNeedsInput,
		},
		{
			name: "error_overrides_stale_streaming_flags_and_unread",
			th: &threadItem{
				ID:     "sess-error",
				Status: protocol.SessionError,
				Unread: true,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleAssistant, Content: "partial", ThoughtStreaming: true, Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-error", Status: protocol.SessionError, Unread: true},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleAssistant, Content: "partial", Streaming: true},
				},
				Thoughts: []client.ThoughtBlock{
					{ThoughtID: "t1", Completed: false},
				},
			},
			wantRunning: false,
			wantDot:     client.SessionCardDotNone,
		},
		{
			name: "stopped_overrides_stale_streaming_flags",
			th: &threadItem{
				ID:     "sess-stopped",
				Status: protocol.SessionStopped,
				Messages: []*timelineMessage{
					{ID: 1, Role: protocol.RoleAssistant, Content: "partial", ThoughtStreaming: true, Done: false},
				},
			},
			sess: protocol.Session{ID: "sess-stopped", Status: protocol.SessionStopped},
			tl: &client.SessionTimeline{
				Messages: []client.TimelineMessage{
					{ID: "m1", Role: protocol.RoleAssistant, Content: "partial", Streaming: true},
				},
				Thoughts: []client.ThoughtBlock{
					{ThoughtID: "t1", Completed: false},
				},
			},
			wantRunning: false,
			wantDot:     client.SessionCardDotNone,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotLayer1 := client.IsSessionEffectivelyRunning(tc.sess, tc.tl)
			if gotLayer1 != tc.wantRunning {
				t.Fatalf("Layer1 IsSessionEffectivelyRunning = %v, want %v", gotLayer1, tc.wantRunning)
			}
			if got := isThreadRunningItem(tc.th); got != tc.wantRunning {
				t.Fatalf("isThreadRunningItem = %v, want %v (Layer1=%v)", got, tc.wantRunning, gotLayer1)
			}
			if got := isThreadRunning(tc.th); got != tc.wantRunning {
				t.Fatalf("isThreadRunning (session_controls) = %v, want %v", got, tc.wantRunning)
			}
			if got := app.isThreadRunning(tc.th); got != tc.wantRunning {
				t.Fatalf("app.isThreadRunning = %v, want %v", got, tc.wantRunning)
			}
			if gotDot := app.threadStatusDot(tc.th); gotDot != tc.wantDot {
				t.Fatalf("app.threadStatusDot = %q, want %q", gotDot, tc.wantDot)
			}
		})
	}
}
