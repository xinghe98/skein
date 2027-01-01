package gui

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
	"golang.org/x/image/bmp"
)

func makeTestPNGSized(t *testing.T, w, h int, col color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode %dx%d PNG: %v", w, h, err)
	}
	return buf.Bytes()
}

func makeTestBMPBytes(t *testing.T, w, h int, col color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, col)
		}
	}
	var buf bytes.Buffer
	if err := bmp.Encode(&buf, img); err != nil {
		t.Fatalf("encode %dx%d BMP: %v", w, h, err)
	}
	return buf.Bytes()
}

func makeTestWebPBytes(t *testing.T) []byte {
	t.Helper()
	// Minimal valid 1x1 VP8 lossless/lossy WebP payload.
	const b64 = "UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA="
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("decode embedded test WebP: %v", err)
	}
	return raw
}

type remoteImageMockRPCServer struct {
	mu           sync.Mutex
	hostID       string
	project      protocol.Project
	session      protocol.Session
	files        map[string][]byte
	readRequests []string
}

func (s *remoteImageMockRPCServer) Mode() protocol.TransportMode { return protocol.TransportSSH }

func (s *remoteImageMockRPCServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &officeMockPipeStream{r: s2cR, w: c2sW}
	srv := &officeMockPipeStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *remoteImageMockRPCServer) serve(st *officeMockPipeStream) {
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
		sendErr := func(msg string) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"error": map[string]any{
					"code":    -32000,
					"message": msg,
				},
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-remote-img-test",
				HostID:        s.hostID,
				HostName:      "remote-dev",
				CurrentSeq:    1,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{CurrentSeq: 1})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK([]protocol.Project{s.project})
		case protocol.MethodSessionList:
			sendOK([]protocol.Session{s.session})
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		case protocol.MethodWorktreeList:
			sendOK([]protocol.WorktreeInfo{})
		case protocol.MethodWorkspaceReadFile:
			var p protocol.WorkspaceReadFileParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.readRequests = append(s.readRequests, p.Path)
			data, ok := s.files[p.Path]
			s.mu.Unlock()
			if !ok {
				sendErr("file not found: " + p.Path)
				continue
			}
			sendOK(protocol.WorkspaceReadFileResult{
				Path:       p.Path,
				SizeBytes:  int64(len(data)),
				Offset:     0,
				DataBase64: base64.StdEncoding.EncodeToString(data),
				EOF:        true,
			})
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func TestInlineImageLoadResolutionCachingAndSecurity(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("HOME", fakeHome)

	wsDir := t.TempDir()
	designDir := filepath.Join(wsDir, "design")
	if err := os.MkdirAll(designDir, 0o755); err != nil {
		t.Fatalf("mkdir design: %v", err)
	}
	pngPath := filepath.Join(designDir, "a.png")
	webpPath := filepath.Join(designDir, "b.webp")
	bmpPath := filepath.Join(designDir, "c.bmp")
	spacedPath := filepath.Join(designDir, "my logo.png")
	regenPath := filepath.Join(designDir, "regen.png")

	if err := os.WriteFile(pngPath, makeTestPNGSized(t, 4, 4, color.RGBA{R: 30, G: 110, B: 220, A: 255}), 0o644); err != nil {
		t.Fatalf("write a.png: %v", err)
	}
	if err := os.WriteFile(webpPath, makeTestWebPBytes(t), 0o644); err != nil {
		t.Fatalf("write b.webp: %v", err)
	}
	if err := os.WriteFile(bmpPath, makeTestBMPBytes(t, 6, 5, color.RGBA{R: 200, G: 80, B: 40, A: 255}), 0o644); err != nil {
		t.Fatalf("write c.bmp: %v", err)
	}
	if err := os.WriteFile(spacedPath, makeTestPNGSized(t, 5, 5, color.RGBA{R: 20, G: 180, B: 90, A: 255}), 0o644); err != nil {
		t.Fatalf("write my logo.png: %v", err)
	}
	if err := os.WriteFile(regenPath, makeTestPNGSized(t, 4, 4, color.RGBA{R: 10, G: 10, B: 200, A: 255}), 0o644); err != nil {
		t.Fatalf("write regen.png v1: %v", err)
	}

	// Agent brain image under fakeHome/.gemini/antigravity-cli/brain/conv-42/option_1.png
	brainDir := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "brain", "conv-42")
	if err := os.MkdirAll(brainDir, 0o755); err != nil {
		t.Fatalf("mkdir brainDir: %v", err)
	}
	brainImg := filepath.Join(brainDir, "option_1.png")
	if err := os.WriteFile(brainImg, makeTestPNGSized(t, 7, 7, color.RGBA{R: 150, G: 90, B: 220, A: 255}), 0o644); err != nil {
		t.Fatalf("write brain option_1.png: %v", err)
	}

	// Outside-workspace arbitrary image (must be rejected).
	outsideImg := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outsideImg, makeTestPNGSized(t, 4, 4, color.RGBA{R: 255, G: 0, B: 0, A: 255}), 0o644); err != nil {
		t.Fatalf("write secret.png: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
		pg.HostCapsule = "local"
	}
	if th := app.activeThread(); th != nil {
		th.HostID = "host-local"
		th.HostCapsule = "local"
		th.WorktreePath = wsDir
	}
	app.diffFiles = []protocol.DiffFileStat{{Path: "design/a.png", Status: "A"}}

	// 1. Workspace PNG, WebP, BMP decode cleanly.
	for _, rel := range []string{"design/a.png", "design/b.webp", "design/c.bmp"} {
		src, err := app.loadMarkdownImage(rel)
		if err != nil || src == nil {
			t.Fatalf("loadMarkdownImage(%q) failed: src=%v err=%v", rel, src, err)
		}
	}

	// 2. file:/// URI with percent-encoded space and query string decodes cleanly.
	spacedURI := "file:///" + strings.ReplaceAll(strings.TrimPrefix(filepath.ToSlash(spacedPath), "/"), " ", "%20") + "?v=2"
	if src, err := app.loadMarkdownImage(spacedURI); err != nil || src == nil {
		t.Fatalf("loadMarkdownImage(%q) failed: src=%v err=%v", spacedURI, src, err)
	}

	// 3. Unique basename resolves via active diffFiles.
	if src, err := app.loadMarkdownImage("a.png"); err != nil || src == nil {
		t.Fatalf("loadMarkdownImage(unique basename a.png) failed: src=%v err=%v", src, err)
	}

	// 4. Local agent brain image resolves via both native path and file:/// URI, and opens in preview pane.
	if src, err := app.loadMarkdownImage(brainImg); err != nil || src == nil {
		t.Fatalf("loadMarkdownImage(brainImg) failed: src=%v err=%v", src, err)
	}
	brainURI := "file:///" + strings.TrimPrefix(filepath.ToSlash(brainImg), "/")
	if src, err := app.loadMarkdownImage(brainURI); err != nil || src == nil {
		t.Fatalf("loadMarkdownImage(brainURI) failed: src=%v err=%v", src, err)
	}
	app.openArtifactPreview(brainImg, protocol.ArtifactCategoryImage)
	if !app.previewOpen || app.previewImage == nil || app.previewErr != "" {
		t.Fatalf("expected local agent brain image preview loaded, open=%v img=%v err=%q", app.previewOpen, app.previewImage, app.previewErr)
	}

	// 5. Cache invalidates immediately when file is overwritten (mtime + size change).
	imgV1, err := app.loadMarkdownImage("design/regen.png")
	if err != nil || imgV1 == nil {
		t.Fatalf("load regen.png v1: %v", err)
	}
	if w1, h1 := ui.ImageSize(imgV1); w1 != 4 || h1 != 4 {
		t.Fatalf("regen.png v1 size = %gx%g, want 4x4", w1, h1)
	}
	if err := os.WriteFile(regenPath, makeTestPNGSized(t, 8, 6, color.RGBA{R: 220, G: 30, B: 30, A: 255}), 0o644); err != nil {
		t.Fatalf("overwrite regen.png v2: %v", err)
	}
	future := time.Now().Add(3 * time.Second)
	_ = os.Chtimes(regenPath, future, future)

	imgV2, err := app.loadMarkdownImage("design/regen.png")
	if err != nil || imgV2 == nil {
		t.Fatalf("load regen.png v2: %v", err)
	}
	if w2, h2 := ui.ImageSize(imgV2); w2 != 8 || h2 != 6 {
		t.Fatalf("expected overwritten regen.png to bypass stale cache (size 8x6), got %gx%g", w2, h2)
	}

	// 6. Security: external URLs, traversal, and arbitrary outside paths remain blocked.
	for _, blocked := range []string{
		"https://example.com/tracker.png",
		"http://127.0.0.1/pixel.png",
		"data:image/png;base64,iVBORw0KGgo=",
		"../secret.png",
		"design/../../secret.png",
		outsideImg,
		"file:///" + strings.TrimPrefix(filepath.ToSlash(outsideImg), "/"),
	} {
		if src, err := app.loadMarkdownImage(blocked); err == nil || src != nil {
			t.Fatalf("expected %q to be rejected, got src=%v err=%v", blocked, src, err)
		}
	}

	// 7. Remote host: absolute workspace path is stripped to workspace-relative,
	// remote agent brain path is allowed through to daemon, arbitrary absolute paths rejected.
	remoteSrv := &remoteImageMockRPCServer{
		hostID: "host-ssh-1",
		project: protocol.Project{
			ID:       "proj-remote",
			HostID:   "host-ssh-1",
			Name:     "RemoteApp",
			RootPath: "/srv/workspaces/remote-app",
		},
		session: protocol.Session{
			ID:        "sess-remote-1",
			HostID:    "host-ssh-1",
			ProjectID: "proj-remote",
			Title:     "Remote Images",
			Harness:   protocol.HarnessOMP,
			Status:    protocol.SessionIdle,
		},
		files: map[string][]byte{
			"design/remote.png": makeTestPNGSized(t, 6, 4, color.RGBA{R: 50, G: 160, B: 210, A: 255}),
			"/home/dev/.gemini/antigravity-cli/brain/conv-9/out.webp": makeTestWebPBytes(t),
		},
	}
	remotePool := client.NewPool(client.PoolOptions{
		SSHDialer:            remoteSrv,
		DisableAutoReconnect: true,
	})
	defer remotePool.Close()

	if err := remotePool.AddHost(protocol.HostInfo{
		ID:      "host-ssh-1",
		Name:    "remote-dev",
		Mode:    protocol.TransportSSH,
		Address: "dev.internal:22",
	}, "tok-remote"); err != nil {
		t.Fatalf("AddHost remote: %v", err)
	}
	if err := remotePool.ConnectHost(context.Background(), "host-ssh-1"); err != nil {
		t.Fatalf("ConnectHost remote: %v", err)
	}
	if _, err := remotePool.ListProjects(context.Background(), "host-ssh-1"); err != nil {
		t.Fatalf("ListProjects remote: %v", err)
	}
	if _, err := remotePool.ListSessions(context.Background(), "host-ssh-1", "", false); err != nil {
		t.Fatalf("ListSessions remote: %v", err)
	}

	remoteApp := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          remotePool,
	})
	defer remoteApp.Close()
	remoteApp.syncFromPool()

	// Absolute path inside remote workspace root -> stripped to "design/remote.png".
	rImg, err := remoteApp.loadMarkdownImage("/srv/workspaces/remote-app/design/remote.png")
	if err != nil || rImg == nil {
		t.Fatalf("expected remote absolute workspace image stripped & decoded, got img=%v err=%v", rImg, err)
	}
	// Remote agent brain image path -> passed through to daemon.
	bImg, err := remoteApp.loadMarkdownImage("/home/dev/.gemini/antigravity-cli/brain/conv-9/out.webp")
	if err != nil || bImg == nil {
		t.Fatalf("expected remote agent brain image decoded, got img=%v err=%v", bImg, err)
	}
	// Remote arbitrary absolute path & traversal -> rejected before RPC.
	if _, err := remoteApp.loadMarkdownImage("/etc/shadow.png"); err == nil {
		t.Fatal("expected arbitrary remote absolute path rejected")
	}
	if _, err := remoteApp.loadMarkdownImage("../escape.png"); err == nil {
		t.Fatal("expected remote relative traversal rejected")
	}
	remoteSrv.mu.Lock()
	reqs := append([]string(nil), remoteSrv.readRequests...)
	remoteSrv.mu.Unlock()
	if len(reqs) != 2 || reqs[0] != "design/remote.png" || reqs[1] != "/home/dev/.gemini/antigravity-cli/brain/conv-9/out.webp" {
		t.Fatalf("unexpected remote ReadWorkspaceFileAll requests: %+v", reqs)
	}
}

func TestInlineImageMarkdownTimelineCarouselMixedGalleryAndClickPreview(t *testing.T) {
	wsDir := t.TempDir()
	designDir := filepath.Join(wsDir, "design")
	if err := os.MkdirAll(designDir, 0o755); err != nil {
		t.Fatalf("mkdir design: %v", err)
	}
	if err := os.WriteFile(filepath.Join(designDir, "a.png"), makeTestPNGSized(t, 120, 80, color.RGBA{R: 35, G: 115, B: 225, A: 255}), 0o644); err != nil {
		t.Fatalf("write a.png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(designDir, "b.webp"), makeTestWebPBytes(t), 0o644); err != nil {
		t.Fatalf("write b.webp: %v", err)
	}
	if err := os.WriteFile(filepath.Join(designDir, "c.png"), makeTestPNGSized(t, 100, 60, color.RGBA{R: 40, G: 170, B: 100, A: 255}), 0o644); err != nil {
		t.Fatalf("write c.png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(designDir, "slide1.png"), makeTestPNGSized(t, 90, 90, color.RGBA{R: 210, G: 130, B: 40, A: 255}), 0o644); err != nil {
		t.Fatalf("write slide1.png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(designDir, "slide2.bmp"), makeTestBMPBytes(t, 90, 90, color.RGBA{R: 160, G: 60, B: 190, A: 255}), 0o644); err != nil {
		t.Fatalf("write slide2.bmp: %v", err)
	}
	showcaseMD := "# Showcase\n\n````carousel\n![Showcase Slide](design/slide1.png)\n````\n\nLinked: [Showcase Link](design/a.png)\n"
	if err := os.WriteFile(filepath.Join(wsDir, "showcase.md"), []byte(showcaseMD), 0o644); err != nil {
		t.Fatalf("write showcase.md: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
		pg.HostCapsule = "local"
	}
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.HostID = "host-local"
	th.HostCapsule = "local"
	th.WorktreePath = wsDir
	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{
			ID:      901,
			MsgKey:  "img-u1",
			Role:    protocol.RoleUser,
			Content: "Show me the design assets",
			Done:    true,
		},
		{
			ID:      902,
			MsgKey:  "img-a1",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Done:    true,
			Content: strings.Join([]string{
				"Here are the generated concepts:",
				"",
				"````carousel",
				"![Slide One](design/slide1.png)",
				"<!-- slide -->",
				"![Slide Two](design/slide2.bmp)",
				"````",
				"",
				"Mixed paragraph with ![Hero Banner](design/c.png) inline.",
				"",
				"Check [Logo Concept A](design/a.png), `design/b.webp`, and hypothetical `design/nonexistent_ghost.png`.",
			}, "\n"),
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)

	// Wait for async image decodes to settle and render cards.
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Slide One") &&
			tt.HasText("Slide Two") &&
			tt.HasText("Hero Banner") &&
			tt.HasText("Logo Concept A") &&
			tt.HasText("b.webp") &&
			tt.HasText("Preview")
	}, "inline image cards decoded and rendered")

	// Verify hypothetical missing implicit image reference does NOT render a broken card or loading placeholder.
	if tt.HasText("Loading preview") {
		t.Fatalf("expected no lingering loading placeholders once images settled; texts=%v", tt.Texts())
	}

	// Clicking an inline image card opens the right-hand artifact preview pane with the image loaded.
	if err := tt.Click("Hero Banner"); err != nil {
		t.Fatalf("click Hero Banner inline image card: %v", err)
	}
	if !app.previewOpen || app.previewImage == nil || !strings.HasSuffix(filepath.ToSlash(app.previewPath), "design/c.png") {
		t.Fatalf("expected clicking Hero Banner to open preview for design/c.png, got open=%v path=%q img=%v err=%q",
			app.previewOpen, app.previewPath, app.previewImage, app.previewErr)
	}

	// Verify Markdown preview pane also renders carousel + gallery images without crashing.
	app.openArtifactPreview("showcase.md", protocol.ArtifactCategoryDocument)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Showcase Slide") && tt.HasText("Showcase Link")
	}, "markdown preview pane carousel and gallery rendered")

	// Verify a message with ONLY non-existent implicit image mentions renders ZERO image cards (auto-hides).
	app.closeArtifactPreview()
	th.Messages = []*timelineMessage{
		{
			ID:      903,
			MsgKey:  "img-ghost",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Done:    true,
			Content: "If you later create `design/future_only.png` we can review it.",
		},
	}
	app.notifyAll()
	for i := 0; i < 6; i++ {
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if tt.HasText("Preview") {
		t.Fatalf("expected non-existent implicit image path to auto-hide with zero Preview cards; texts=%v", tt.Texts())
	}

	// Zero reactive hygiene violations!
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
		t.Errorf("store writes: %v", sw)
	}
}

func TestQuestionCardMarkdownAndArtifactQuickPreviewChip(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("HOME", fakeHome)

	wsDir := t.TempDir()
	brainDir := filepath.Join(fakeHome, ".gemini", "antigravity-cli", "brain", "conv-q1")
	if err := os.MkdirAll(brainDir, 0o755); err != nil {
		t.Fatalf("mkdir brainDir: %v", err)
	}
	optImgPath := filepath.Join(brainDir, "opt_1.png")
	if err := os.WriteFile(optImgPath, makeTestPNGSized(t, 64, 48, color.RGBA{R: 70, G: 130, B: 200, A: 255}), 0o644); err != nil {
		t.Fatalf("write opt_1.png: %v", err)
	}
	optionsMDPath := filepath.Join(brainDir, "illustration_options.md")
	optionsMD := "# Illustration Options\n\n![Warm Editorial](" + filepath.ToSlash(optImgPath) + ")\n"
	if err := os.WriteFile(optionsMDPath, []byte(optionsMD), 0o644); err != nil {
		t.Fatalf("write illustration_options.md: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
		pg.HostCapsule = "local"
	}
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.HostID = "host-local"
	th.HostCapsule = "local"
	th.WorktreePath = wsDir

	inputJSON, _ := json.Marshal(map[string]any{"Path": optionsMDPath})
	th.Messages = []*timelineMessage{
		{
			ID:      950,
			MsgKey:  "q-u1",
			Role:    protocol.RoleUser,
			Content: "Design illustration directions",
			Done:    true,
		},
		{
			ID:      951,
			MsgKey:  "q-a1",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessAntigravity,
			Done:    true,
			Content: "I generated four illustration candidates and documented them for review.",
			ToolCalls: []client.ToolCallState{
				{
					ToolCallID: "tc-write-opts",
					Name:       "write_file",
					Kind:       "edit",
					Input:      inputJSON,
					Locations:  []protocol.FileLocation{{Path: optionsMDPath}},
					Status:     "done",
				},
			},
		},
	}
	th.PendingApproval = &protocol.ApprovalRequest{
		ApprovalID: "apr-illus-choice",
		SessionID:  th.ID,
		Kind:       protocol.ApprovalQuestion,
		Boundary:   protocol.BoundaryQuestion,
		Title:      "Choose Illustration Style",
		Questions: []protocol.QuestionPrompt{
			{
				ID:       "direction",
				Header:   "Direction",
				Question: "Which visual direction fits best? Review illustration_options.md before choosing.",
				Options: []protocol.QuestionOption{
					{ID: "warm", Label: "Warm Editorial"},
					{ID: "minimal", Label: "Geometric Minimal"},
				},
			},
		},
	}
	app.syncQuestionDraftForApproval(th.PendingApproval)
	app.toggleQuestionOption(th.PendingApproval, th.PendingApproval.Questions[0], 0, "warm")
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	if !tt.HasText("illustration_options.md") {
		t.Fatalf("expected quick-preview chip for illustration_options.md in question card; texts=%v", tt.Texts())
	}

	if err := tt.Click("illustration_options.md · Preview"); err != nil {
		t.Fatalf("click quick-preview chip: %v", err)
	}
	if !app.previewOpen {
		t.Fatalf("expected app.previewOpen == true after clicking question artifact chip")
	}
	if !strings.HasSuffix(filepath.ToSlash(app.previewPath), "illustration_options.md") {
		t.Fatalf("unexpected app.previewPath = %q, want suffix illustration_options.md", app.previewPath)
	}
	if app.previewTable == nil || !strings.Contains(app.previewTable.TextPreview, "Illustration Options") {
		t.Fatalf("expected illustration_options.md content loaded in preview pane, got table=%+v err=%q", app.previewTable, app.previewErr)
	}
	// Question selection must remain completely undisturbed after opening preview!
	if !app.questionSelected["direction"]["warm"] || th.PendingApproval == nil {
		t.Fatalf("expected question selection preserved after clicking preview chip: selected=%v pending=%v",
			app.questionSelected, th.PendingApproval)
	}

	// Zero reactive hygiene violations!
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
		t.Errorf("store writes: %v", sw)
	}
}

func TestInlineImageOverflowCapSubagentHandoffAndMixedDedup(t *testing.T) {
	wsDir := t.TempDir()
	designDir := filepath.Join(wsDir, "design")
	if err := os.MkdirAll(designDir, 0o755); err != nil {
		t.Fatalf("mkdir design: %v", err)
	}
	for i := 1; i <= 10; i++ {
		p := filepath.Join(designDir, "opt_"+string(rune('a'+i-1))+".png")
		if err := os.WriteFile(p, makeTestPNGSized(t, 40, 40, color.RGBA{R: uint8(20 * i), G: 110, B: 200, A: 255}), 0o644); err != nil {
			t.Fatalf("write opt %d: %v", i, err)
		}
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
		pg.HostCapsule = "local"
	}
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.HostID = "host-local"
	th.HostCapsule = "local"
	th.WorktreePath = wsDir
	th.PendingApproval = nil

	// 1. Verify mixed-paragraph explicit image is deduplicated from galleryImages,
	// while table-cell explicit images and linked images remain in galleryImages.
	mdDedup := "Intro ![Inline Hero](design/opt_a.png) text.\n\n| Col | Img |\n| --- | --- |\n| 1 | ![Table Shot](design/opt_b.png) |\n\nSee [Linked C](design/opt_c.png) and [Dup A](design/opt_a.png).\n"
	meta := app.cachedMarkdownMeta(mdDedup, false)
	if !meta.hasRichBlocks || !meta.hasTables {
		t.Fatalf("expected hasRichBlocks=true and hasTables=true, got %+v", meta)
	}
	if len(meta.galleryImages) != 2 {
		t.Fatalf("expected 2 deduplicated gallery images (opt_b table + opt_c link, excluding in-place opt_a), got %+v", meta.galleryImages)
	}

	// 2. Render 10-image gallery + explicit missing embed + subagent handoff image.
	var links []string
	for i := 1; i <= 10; i++ {
		letter := string(rune('a' + i - 1))
		links = append(links, "[Concept "+strings.ToUpper(letter)+"](design/opt_"+letter+".png)")
	}
	th.Messages = []*timelineMessage{
		{
			ID:      980,
			MsgKey:  "cap-a1",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Done:    true,
			Content: "Gallery: " + strings.Join(links, ", ") + "\n\n![Missing Spec](design/missing_explicit.png)\n",
			Activity: client.ActivitySummary{
				SubagentCount: 1,
				TotalCount:    1,
				Items: []client.ActivityItem{
					{
						ID:       "sub-img-gen",
						Category: client.ActivityCategorySubagent,
						Title:    "Image Generator",
						Status:   "done",
						Collab: &client.SubagentCollab{
							DisplayName: "Illustrator",
							TypeCode:    "image",
							Phase:       "reported",
							Handoff:     "Generated banner saved to `design/opt_j.png`.",
						},
					},
				},
			},
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Concept A") && tt.HasText("+2 Images") && tt.HasText("Missing Spec")
	}, "capped gallery, +2 Images pill, and explicit missing placeholder rendered")

	// Clicking "+2 Images" reveals the remaining 2 concepts.
	if err := tt.Click("+2 Images"); err != nil {
		t.Fatalf("click +2 Images expand pill: %v", err)
	}
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Concept I") && tt.HasText("Concept J") && !tt.HasText("+2 Images")
	}, "expanded gallery shows remaining images")

	// 3. Dedicated subagent handoff message: verify Illustrator's handoff renders inline image card + Preview inside collab ledger.
	th.Messages = []*timelineMessage{
		{
			ID:      981,
			MsgKey:  "sub-handoff-a1",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Done:    true,
			Content: "Subagent finished rendering the banner.",
			Activity: client.ActivitySummary{
				SubagentCount: 1,
				TotalCount:    1,
				Items: []client.ActivityItem{
					{
						ID:       "sub-img-gen",
						Category: client.ActivityCategorySubagent,
						Title:    "Image Generator",
						Status:   "done",
						Collab: &client.SubagentCollab{
							DisplayName: "Illustrator",
							TypeCode:    "image",
							Phase:       "reported",
							Handoff:     "Generated banner saved to `design/opt_j.png`.",
						},
					},
				},
			},
		},
	}
	app.notifyAll()
	tt.Frame()

	if err := tt.Click("Illustrator"); err != nil {
		t.Fatalf("click Illustrator colleague card: %v", err)
	}
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("opt_j.png") && tt.HasText("Preview")
	}, "subagent handoff inline image card rendered inside ledger")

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
		t.Errorf("store writes: %v", sw)
	}
}

func TestInlineImagesDataURIBrokenErrorLinkedAffordanceEmphasisStripAndPersistExpand(t *testing.T) {
	wsDir := t.TempDir()
	designDir := filepath.Join(wsDir, "design")
	if err := os.MkdirAll(designDir, 0o755); err != nil {
		t.Fatalf("mkdir design: %v", err)
	}
	pngBytes := makeTestPNGSized(t, 48, 36, color.RGBA{R: 55, G: 130, B: 230, A: 255})
	if err := os.WriteFile(filepath.Join(designDir, "linked.png"), pngBytes, 0o644); err != nil {
		t.Fatalf("write linked.png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(designDir, "quoted.png"), pngBytes, 0o644); err != nil {
		t.Fatalf("write quoted.png: %v", err)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
	}
	th := app.activeThread()
	th.HostID = "host-local"
	th.WorktreePath = wsDir
	th.PendingApproval = nil

	// 1. Offline data:image/png;base64 and data:image/svg+xml decode cleanly; non-image data: rejected.
	validPNGDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	validSVGDataURI := `data:image/svg+xml,<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24"><rect width="24" height="24" fill="blue"/></svg>`
	if src, err := app.loadMarkdownImage(validPNGDataURI); err != nil || src == nil {
		t.Fatalf("valid PNG data URI failed: src=%v err=%v", src, err)
	}
	if src, err := app.loadMarkdownImage(validSVGDataURI); err != nil || src == nil {
		t.Fatalf("valid SVG data URI failed: src=%v err=%v", src, err)
	}
	if _, err := app.loadMarkdownImage("data:text/html,<script>alert(1)</script>"); err == nil {
		t.Fatal("expected non-image data:text/html URI rejected")
	}

	// 2. stripParagraphImageSpans preserves valid emphasis delimiters when stripping mixed-para images.
	checkStrip := func(md, want string) {
		t.Helper()
		d := parser.Parse(md)
		_, spans, _ := extractParagraphLocalImages(d, 1)
		got := stripParagraphImageSpans(d, 1, d.Block(1), spans)
		if got != want {
			t.Errorf("stripParagraphImageSpans(%q) = %q, want %q", md, got, want)
		}
	}
	checkStrip("**See ![alt](design/linked.png)**", "**See**")
	checkStrip("**![alt](design/linked.png) See**", "**See**")
	checkStrip("*Note ![alt](design/linked.png)*", "*Note*")
	checkStrip("**![alt](design/linked.png)**", "")

	// 3. filterDesktopGalleryImageRefs keeps very-deep-quoted (>6) images un-suppressed while deduping shallow quotes.
	shallowQuoteMD := "> See ![Quoted](design/quoted.png) here."
	if filtered := filterDesktopGalleryImageRefs(shallowQuoteMD, protocol.ExtractMarkdownGalleryImageRefs(shallowQuoteMD)); len(filtered) != 0 {
		t.Fatalf("shallow quote image is rendered in-place, expected 0 gallery dups, got %+v", filtered)
	}
	deepQuoteMD := "> > > > ![Deep](design/quoted.png)"
	deepRefs := []protocol.MarkdownImageRef{{RawURL: "design/quoted.png", NormalizedPath: "design/quoted.png", Alt: "Deep", Explicit: true}}
	if filtered := filterDesktopGalleryImageRefs(deepQuoteMD, deepRefs); len(filtered) != 0 {
		t.Fatalf("depth-4 quote is rendered in-place by custom Block hook (max depth 6), expected 0 gallery dups, got %+v", filtered)
	}
	tooDeepQuoteMD := "> > > > > > > ![Deep](design/quoted.png)"
	if filtered := filterDesktopGalleryImageRefs(tooDeepQuoteMD, deepRefs); len(filtered) != 1 {
		t.Fatalf("depth-7 quote exceeds markdownMaxCustomQuoteDepth=6 and disables custom Block hook, expected gallery ref preserved, got %+v", filtered)
	}

	// 4. Headless render: linked image preserves external URL affordance, broken image shows error summary,
	//    quote renders inline image cleanly, and data:image renders inline.
	th.Messages = []*timelineMessage{
		{
			ID:      992,
			MsgKey:  "img-reg-1",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Done:    true,
			Content: strings.Join([]string{
				"[![Badge Shot](design/linked.png)](https://example.com/docs)",
				"",
				"![Broken Asset](design/does_not_exist.png)",
				"",
				"![Inline Data](" + validPNGDataURI + ")",
				"",
				"> See ![Quoted Shot](design/quoted.png) inside quote.",
			}, "\n"),
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Badge Shot") &&
			tt.HasText("example.com ↗") &&
			tt.HasText("Broken Asset") &&
			tt.HasText("File not found") &&
			tt.HasText("Inline Data") &&
			tt.HasText("Quoted Shot")
	}, "linked image affordance, broken error summary, data URI image, and quoted inline image rendered")

	// Clicking external link affordance on [![Badge Shot](design/linked.png)](https://example.com/docs) opens URL!
	clickAccessLink(t, tt, "example.com ↗")
	if got := tt.OpenedURLs(); len(got) == 0 || got[0] != "https://example.com/docs" {
		t.Fatalf("expected external link affordance to open https://example.com/docs, got %q", got)
	}

	// 5. Persist expandAll state across virtual-list unmount/remount via isInlineImageStripExpanded.
	stripKey := "persist-strip-test"
	if app.isInlineImageStripExpanded(stripKey) {
		t.Fatal("expected strip initially collapsed")
	}
	app.setInlineImageStripExpanded(stripKey, true)
	if !app.isInlineImageStripExpanded(stripKey) {
		t.Fatal("expected strip expanded state persisted on App")
	}
	assertZeroReactiveHygiene(t, tt, "inline-images-regression-suite")
}
