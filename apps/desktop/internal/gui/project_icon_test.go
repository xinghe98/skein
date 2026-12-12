package gui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func makeTestProjectIconPNG(t *testing.T, w, h int, c color.RGBA) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestDecodeProjectIconBitmapCachingAndInvalidHandling(t *testing.T) {
	defaultProjectIconCache.reset()
	defer defaultProjectIconCache.reset()

	validB64 := makeTestProjectIconPNG(t, 12, 12, color.RGBA{R: 56, G: 132, B: 244, A: 255})

	// 1. Valid PNG decodes cleanly and caches by iconHash.
	bmp1 := decodeProjectIconBitmap("hash-blue-12", validB64)
	if bmp1 == nil {
		t.Fatalf("expected non-nil *ui.Bitmap for valid PNG base64")
	}
	if w, h := bmp1.Size(); w != 12 || h != 12 {
		t.Fatalf("decoded bitmap size = %dx%d, want 12x12", w, h)
	}
	bmp2 := decodeProjectIconBitmap("hash-blue-12", validB64)
	if bmp2 != bmp1 {
		t.Fatalf("expected cache hit returning identical *ui.Bitmap pointer for same iconHash")
	}

	// 2. Fallback hash when iconHash is empty still caches cleanly.
	bmpNoHash1 := decodeProjectIconBitmap("", validB64)
	bmpNoHash2 := decodeProjectIconBitmap("", validB64)
	if bmpNoHash1 == nil || bmpNoHash2 != bmpNoHash1 {
		t.Fatalf("expected fallback base64 hash cache hit, got %p vs %p", bmpNoHash1, bmpNoHash2)
	}

	// 3. Empty base64 returns nil even if iconHash is non-empty.
	if got := decodeProjectIconBitmap("hash-blue-12", ""); got != nil {
		t.Fatalf("expected nil for empty base64, got %v", got)
	}
	if got := decodeProjectIconBitmap("", "   "); got != nil {
		t.Fatalf("expected nil for whitespace base64, got %v", got)
	}

	// 4. Invalid base64 and corrupt non-PNG bytes safely return nil and are negatively cached.
	beforeLen := defaultProjectIconCache.len()
	if got := decodeProjectIconBitmap("bad-b64-hash", "!!!not-valid-base64!!!"); got != nil {
		t.Fatalf("expected nil for invalid base64, got %v", got)
	}
	corruptB64 := base64.StdEncoding.EncodeToString([]byte("definitely not a png image"))
	if got := decodeProjectIconBitmap("corrupt-png-hash", corruptB64); got != nil {
		t.Fatalf("expected nil for corrupt PNG bytes, got %v", got)
	}
	if defaultProjectIconCache.len() != beforeLen+2 {
		t.Fatalf("expected negative cache entries for invalid payloads; len=%d, want %d", defaultProjectIconCache.len(), beforeLen+2)
	}
	// Repeat lookups must hit negative cache and still return nil cleanly.
	if got := decodeProjectIconBitmap("bad-b64-hash", "!!!not-valid-base64!!!"); got != nil {
		t.Fatalf("expected nil on negative cache hit for bad base64")
	}
	if got := decodeProjectIconBitmap("corrupt-png-hash", corruptB64); got != nil {
		t.Fatalf("expected nil on negative cache hit for corrupt PNG")
	}

	// 5. Bounded cache never exceeds its configured max capacity.
	bounded := newProjectIconCache(4)
	for i := 0; i < 10; i++ {
		if bmp := bounded.decode(fmt.Sprintf("evict-hash-%d", i), validB64); bmp == nil {
			t.Fatalf("bounded decode %d returned nil", i)
		}
	}
	if got := bounded.len(); got > 4 {
		t.Fatalf("bounded cache grew past capacity: len=%d, max=4", got)
	}
}

type projectIconMockServer struct {
	mu        sync.Mutex
	hostID    string
	hostName  string
	projects  []protocol.Project
	worktrees map[string][]protocol.WorktreeInfo
	sessions  []protocol.Session
	usage     protocol.UsageSummaryResult

	seq       atomic.Uint64
	activeSrv *railPipeStream
}

func newProjectIconMockServer() *projectIconMockServer {
	s := &projectIconMockServer{
		hostID:    "host-icon-gui",
		hostName:  "iconbox",
		worktrees: make(map[string][]protocol.WorktreeInfo),
	}
	s.seq.Store(1)
	return s
}

func (m *projectIconMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *projectIconMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &railPipeStream{r: bufio.NewReader(s2cR), rc: s2cR, w: c2sW}
	srv := &railPipeStream{r: bufio.NewReader(c2sR), rc: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *projectIconMockServer) pushProjectUpdated(proj protocol.Project) {
	m.mu.Lock()
	for i := range m.projects {
		if m.projects[i].ID == proj.ID {
			m.projects[i] = proj
			break
		}
	}
	srv := m.activeSrv
	m.mu.Unlock()
	if srv == nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: proj,
	})
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *projectIconMockServer) serve(st *railPipeStream) {
	defer st.Close()
	sendOK := func(reqID json.RawMessage, res any) {
		resp, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      reqID,
			"result":  res,
		})
		_ = st.WriteFrame(context.Background(), resp)
	}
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
		reqID := append(json.RawMessage(nil), req.ID...)
		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(reqID, protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-icon-test",
				HostID:        m.hostID,
				HostName:      m.hostName,
				CurrentSeq:    m.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(reqID, protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: m.seq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			m.mu.Lock()
			m.activeSrv = st
			m.mu.Unlock()
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			m.mu.Lock()
			out := append([]protocol.Project(nil), m.projects...)
			m.mu.Unlock()
			sendOK(reqID, out)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			m.mu.Lock()
			out := append([]protocol.WorktreeInfo(nil), m.worktrees[p.ProjectID]...)
			m.mu.Unlock()
			sendOK(reqID, out)
		case protocol.MethodWorktreeBranches:
			sendOK(reqID, []protocol.BranchRef{{Name: "main", Current: true, IsDefault: true}})
		case protocol.MethodSessionList:
			m.mu.Lock()
			out := append([]protocol.Session(nil), m.sessions...)
			m.mu.Unlock()
			sendOK(reqID, out)
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodUsageSummary:
			m.mu.Lock()
			u := m.usage
			m.mu.Unlock()
			sendOK(reqID, u)
		case protocol.MethodPeerList:
			sendOK(reqID, protocol.PeerListResult{})
		case protocol.MethodPeerPolicyGet:
			sendOK(reqID, protocol.DefaultPeerPolicy())
		default:
			sendOK(reqID, map[string]any{})
		}
	}
}

func TestDesktopProjectLogoLiveNotifyAndAllSurfaces(t *testing.T) {
	defaultProjectIconCache.reset()
	defer defaultProjectIconCache.reset()

	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	srv := newProjectIconMockServer()
	srv.projects = []protocol.Project{
		{
			ID:            "proj-nebula",
			HostID:        srv.hostID,
			Name:          "nebula",
			RootPath:      "/workspace/nebula",
			DefaultBranch: "main",
		},
		{
			ID:            "proj-orbit",
			HostID:        srv.hostID,
			Name:          "orbit",
			RootPath:      "/workspace/orbit",
			DefaultBranch: "main",
		},
	}
	srv.worktrees["proj-nebula"] = []protocol.WorktreeInfo{
		{ID: "wt-neb-main", ProjectID: "proj-nebula", Name: "main", Path: "/workspace/nebula", Branch: "main", IsMain: true},
	}
	srv.worktrees["proj-orbit"] = []protocol.WorktreeInfo{
		{ID: "wt-orb-main", ProjectID: "proj-orbit", Name: "main", Path: "/workspace/orbit", Branch: "main", IsMain: true},
	}
	srv.sessions = []protocol.Session{
		{
			ID:         "sess-nebula-1",
			ProjectID:  "proj-nebula",
			HostID:     srv.hostID,
			WorktreeID: "wt-neb-main",
			Title:      "Wire nebula project icon badge",
			Harness:    protocol.HarnessCodex,
			Model:      "gpt-5.3-codex",
			Status:     protocol.SessionIdle,
			CreatedAt:  now.Add(-5 * time.Minute),
			UpdatedAt:  now.Add(-2 * time.Minute),
		},
		{
			ID:         "sess-orbit-1",
			ProjectID:  "proj-orbit",
			HostID:     srv.hostID,
			WorktreeID: "wt-orb-main",
			Title:      "Keep orbit fallback monogram",
			Harness:    protocol.HarnessOMP,
			Model:      "anthropic/claude-opus-4-6",
			Status:     protocol.SessionIdle,
			CreatedAt:  now.Add(-15 * time.Minute),
			UpdatedAt:  now.Add(-10 * time.Minute),
		},
	}
	fromTime := now.AddDate(0, 0, -29)
	srv.usage = protocol.UsageSummaryResult{
		Range:         protocol.UsageRange30D,
		From:          &fromTime,
		To:            now,
		PricingSource: protocol.UsagePricingSourceOnline,
		Totals: protocol.UsageTotals{
			Sessions:     2,
			Turns:        4,
			InputTokens:  10_000,
			OutputTokens: 2_500,
			TotalTokens:  12_500,
			CostUSD:      0.48,
		},
		ByProject: []protocol.UsageProjectBreakdown{
			{
				ProjectID:   "proj-nebula",
				ProjectName: "nebula",
				Sessions:    1,
				Turns:       2,
				TotalTokens: 7_500,
				TokenShare:  0.60,
				CostUSD:     0.30,
			},
			{
				ProjectID:   "proj-orbit",
				ProjectName: "orbit",
				Sessions:    1,
				Turns:       2,
				TotalTokens: 5_000,
				TokenShare:  0.40,
				CostUSD:     0.18,
			},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      srv.hostID,
		Name:    srv.hostName,
		Mode:    protocol.TransportLocal,
		Address: "mock://iconbox",
	}, "icon-test-token"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListProjects(ctx, srv.hostID); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := pool.ListSessions(ctx, srv.hostID, "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTesterWith(app.View, 1380, 960, ui.TesterOptions{Now: now})
	waitFor := func(desc string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			tt.Frame()
			if cond() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		tt.Frame()
		if !cond() {
			t.Fatalf("timed out waiting for %s; texts=%v access=%+v", desc, tt.Texts(), tt.AccessAll())
		}
	}

	hasColorInRect := func(r ui.Rect, want color.RGBA) bool {
		frame := tt.Image()
		if frame == nil || r.W <= 0 || r.H <= 0 {
			return false
		}
		b := frame.Bounds()
		x0 := max(b.Min.X, int(r.X))
		y0 := max(b.Min.Y, int(r.Y))
		x1 := min(b.Max.X, int(r.X+r.W))
		y1 := min(b.Max.Y, int(r.Y+r.H))
		diff := func(a, c uint8) int {
			if a > c {
				return int(a - c)
			}
			return int(c - a)
		}
		matches := 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				px := frame.RGBAAt(x, y)
				if px.A >= 200 && diff(px.R, want.R) <= 12 && diff(px.G, want.G) <= 12 && diff(px.B, want.B) <= 12 {
					matches++
					if matches >= 16 {
						return true
					}
				}
			}
		}
		return false
	}

	nebulaLogoColor := color.RGBA{R: 120, G: 80, B: 230, A: 255}

	// 1. Before icon arrives: both projects show fallback letter badges ("NE", "OR"),
	//    zero logo pixels in the sidebar group header, and zero RoleImage in Settings -> Projects.
	waitFor("initial projects hydrated in sidebar", func() bool {
		return tt.HasText("▾ nebula") && tt.HasText("▾ orbit")
	})
	if !tt.HasText("NE") || !tt.HasText("OR") {
		t.Fatalf("expected fallback monogram badges NE and OR before icon push; texts=%v", tt.Texts())
	}
	nebHdr, ok := tt.AccessByRole(ui.RoleButton, "nebula")
	if !ok {
		t.Fatalf("missing nebula group header button")
	}
	if hasColorInRect(nebHdr.Bounds, nebulaLogoColor) {
		t.Fatalf("did not expect nebula logo pixels before icon push")
	}
	app.openSettings(settingsPageProjects)
	tt.Frame()
	if acc, found := tt.AccessByRole(ui.RoleImage, "nebula"); found {
		t.Fatalf("did not expect RoleImage for nebula before icon push, got %+v", acc)
	}
	if acc, found := tt.AccessByRole(ui.RoleImage, "orbit"); found {
		t.Fatalf("did not expect RoleImage for orbit before icon push, got %+v", acc)
	}
	app.closeSettings()
	tt.Frame()

	// 2. Live NotifyProjectUpdated delivers a valid PNG icon for proj-nebula.
	nebulaIconB64 := makeTestProjectIconPNG(t, 16, 16, nebulaLogoColor)
	srv.pushProjectUpdated(protocol.Project{
		ID:            "proj-nebula",
		HostID:        srv.hostID,
		Name:          "nebula",
		RootPath:      "/workspace/nebula",
		DefaultBranch: "main",
		IconPNGBase64: nebulaIconB64,
		IconHash:      "nebula-png-hash-v1",
		IconSource:    "logo.png",
	})

	waitFor("nebula sidebar group header switches from NE monogram to raster logo image", func() bool {
		hdr, found := tt.AccessByRole(ui.RoleButton, "nebula")
		return found && !tt.HasText("NE") && hasColorInRect(hdr.Bounds, nebulaLogoColor)
	})
	// Orbit has no icon, so its fallback monogram must remain intact.
	if !tt.HasText("OR") {
		t.Fatalf("expected orbit fallback monogram OR to remain visible; texts=%v", tt.Texts())
	}
	if orbHdr, found := tt.AccessByRole(ui.RoleButton, "orbit"); found && hasColorInRect(orbHdr.Bounds, nebulaLogoColor) {
		t.Fatalf("did not expect logo pixels on iconless orbit group header")
	}

	// 3. Attention view thread row renders nebula logo bitmap and orbit fallback OR.
	app.sidebarView = "attention"
	app.notifySidebar()
	tt.Frame()
	if tt.HasText("NE") {
		t.Fatalf("Attention view must not render NE fallback when nebula icon is loaded; texts=%v", tt.Texts())
	}
	if !tt.HasText("OR") {
		t.Fatalf("Attention view must still render OR fallback for iconless orbit; texts=%v", tt.Texts())
	}
	nebThreadAcc, ok := tt.AccessByRole(ui.RoleButton, "Wire nebula project icon badge")
	if !ok || !hasColorInRect(nebThreadAcc.Bounds, nebulaLogoColor) {
		t.Fatalf("expected nebula logo bitmap painted inside Attention view thread row; ok=%v bounds=%+v", ok, nebThreadAcc.Bounds)
	}

	// 4. Open Project Modal renders nebula logo bitmap and orbit fallback.
	app.openProjectModal(false)
	tt.Frame()
	if tt.HasText("NE") {
		t.Fatalf("Open Project modal must not render NE fallback when nebula icon is loaded; texts=%v", tt.Texts())
	}
	modalNebAcc, ok := tt.AccessByRole(ui.RoleButton, "nebula")
	if !ok || !hasColorInRect(modalNebAcc.Bounds, nebulaLogoColor) {
		t.Fatalf("expected nebula logo bitmap painted inside Open Project modal row; ok=%v bounds=%+v", ok, modalNebAcc.Bounds)
	}
	app.closeOpenProjectModal(true)
	tt.Frame()

	// 5. Settings -> Projects renders nebula RoleImage (24x24) and orbit fallback OR.
	app.openSettings(settingsPageProjects)
	tt.Frame()
	settingsImgAcc, hasSettingsImg := tt.AccessByRole(ui.RoleImage, "nebula")
	if !hasSettingsImg || settingsImgAcc.Bounds.W < 23 || settingsImgAcc.Bounds.H < 23 {
		t.Fatalf("expected 24x24 nebula RoleImage in Settings -> Projects; ok=%v acc=%+v", hasSettingsImg, settingsImgAcc)
	}
	if tt.HasText("NE") {
		t.Fatalf("Settings -> Projects must not render NE fallback when nebula icon is loaded; texts=%v", tt.Texts())
	}
	if !tt.HasText("OR") {
		t.Fatalf("expected orbit fallback monogram OR in Settings -> Projects; texts=%v", tt.Texts())
	}
	if _, hasOrbImg := tt.AccessByRole(ui.RoleImage, "orbit"); hasOrbImg {
		t.Fatalf("did not expect RoleImage for iconless orbit in Settings -> Projects")
	}

	// 6. Settings -> Usage -> By Project resolves nebula icon via projectIconForID (20x20 RoleImage).
	app.openSettings(settingsPageUsage)
	waitFor("Usage By Project renders nebula logo RoleImage", func() bool {
		acc, hasImg := tt.AccessByRole(ui.RoleImage, "nebula")
		return !app.usageLoading && tt.HasText("By Project") && hasImg && acc.Bounds.W >= 19 && acc.Bounds.H >= 19 && tt.HasText("OR")
	})
	if _, hasOrbImg := tt.AccessByRole(ui.RoleImage, "orbit"); hasOrbImg {
		t.Fatalf("did not expect RoleImage for iconless orbit in Usage -> By Project")
	}
	app.closeSettings()
	tt.Frame()

	// 7. Clearing proj-nebula icon via NotifyProjectUpdated reverts cleanly to NE monogram.
	app.sidebarView = "projects"
	app.notifySidebar()
	tt.Frame()
	srv.pushProjectUpdated(protocol.Project{
		ID:            "proj-nebula",
		HostID:        srv.hostID,
		Name:          "nebula",
		RootPath:      "/workspace/nebula",
		DefaultBranch: "main",
	})
	waitFor("nebula sidebar group header reverts to NE monogram after icon cleared", func() bool {
		hdr, found := tt.AccessByRole(ui.RoleButton, "nebula")
		return found && tt.HasText("NE") && !hasColorInRect(hdr.Bounds, nebulaLogoColor)
	})

	// 8. Reactive hygiene must remain completely clean.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("detected %d static effects:\n%v", len(st), st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}
