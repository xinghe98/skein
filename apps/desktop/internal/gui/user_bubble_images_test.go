package gui

import (
	"encoding/base64"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestUserBubbleStagedImagePreviewAndClickOpensArtifactPreview(t *testing.T) {
	wsDir := t.TempDir()
	inboxDir := filepath.Join(wsDir, ".skein", "inbox")
	if err := os.MkdirAll(inboxDir, 0o755); err != nil {
		t.Fatalf("mkdir inbox: %v", err)
	}
	stagedRel := ".skein/inbox/screenshot-01.png"
	stagedAbs := filepath.Join(wsDir, filepath.FromSlash(stagedRel))
	if err := os.WriteFile(stagedAbs, makeTestPNGSized(t, 120, 80, color.RGBA{R: 40, G: 130, B: 230, A: 255}), 0o644); err != nil {
		t.Fatalf("write staged png: %v", err)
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
	rawAtts := []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentFile, Path: stagedRel},
	}
	th.Messages = []*timelineMessage{
		{
			ID:             1201,
			MsgKey:         "u-staged-img",
			Role:           protocol.RoleUser,
			Attachments:    formatTimelineAttachmentChips(rawAtts, nil),
			RawAttachments: rawAtts,
			Content:        "Please inspect this sidebar layout screenshot.",
			Done:           true,
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		btn, ok := tt.AccessByRole(ui.RoleButton, "screenshot-01.png")
		return ok && btn.Bounds.W >= userBubbleSingleMinW && btn.Bounds.H >= userBubbleSingleMinH
	}, "staged user bubble image preview thumbnail rendered")

	// The image attachment should render as a thumbnail button, NOT as a plain "@screenshot-01.png" text chip.
	if tt.HasText("@screenshot-01.png") {
		t.Fatalf("expected loaded image attachment to render as thumbnail preview rather than text chip; texts=%v", tt.Texts())
	}

	// Clicking the thumbnail opens the right-hand artifact preview pane with the image loaded.
	btn, ok := tt.AccessByRole(ui.RoleButton, "screenshot-01.png")
	if !ok {
		t.Fatalf("missing image thumbnail button screenshot-01.png")
	}
	tt.ClickAt(ui.Point{X: btn.Bounds.X + btn.Bounds.W/2, Y: btn.Bounds.Y + btn.Bounds.H/2})
	if !app.previewOpen || app.previewImage == nil || !strings.HasSuffix(filepath.ToSlash(app.previewPath), stagedRel) {
		t.Fatalf("expected clicking user bubble thumbnail to open preview for %q, got open=%v path=%q img=%v err=%q",
			stagedRel, app.previewOpen, app.previewPath, app.previewImage, app.previewErr)
	}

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

func TestUserBubbleOptimisticInlineBase64ImageImmediatePreview(t *testing.T) {
	pngBytes := makeTestPNGSized(t, 64, 48, color.RGBA{R: 220, G: 90, B: 60, A: 255})
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil
	rawAtts := []protocol.ContextAttachment{
		{
			Kind:    "image",
			Path:    "pasted-clip.png",
			Content: dataURI,
		},
	}
	th.Messages = []*timelineMessage{
		{
			ID:             1202,
			MsgKey:         "opt-inline-img",
			Role:           protocol.RoleUser,
			Attachments:    formatTimelineAttachmentChips(rawAtts, nil),
			RawAttachments: rawAtts,
			Content:        "",
			IsOptimistic:   true,
			ClientMsgID:    "cid-inline-1",
			Done:           true,
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	// Inline data URI decodes immediately on the first frame (zero wait required).
	btn, ok := tt.AccessByRole(ui.RoleButton, "pasted-clip.png")
	if !ok || btn.Bounds.W < userBubbleSingleMinW || btn.Bounds.H < userBubbleSingleMinH {
		t.Fatalf("expected immediate inline base64 thumbnail button (min %.0fx%.0f), got ok=%v acc=%+v",
			userBubbleSingleMinW, userBubbleSingleMinH, ok, btn)
	}
	if tt.HasText("Loading preview") {
		t.Fatalf("optimistic inline base64 image must not linger in loading state; texts=%v", tt.Texts())
	}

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

func TestUserBubbleMixedImageFileAndSessionAttachments(t *testing.T) {
	wsDir := t.TempDir()
	inboxDir := filepath.Join(wsDir, ".skein", "inbox")
	if err := os.MkdirAll(inboxDir, 0o755); err != nil {
		t.Fatalf("mkdir inbox: %v", err)
	}
	img1Rel := ".skein/inbox/mock-1.png"
	img2Rel := ".skein/inbox/mock-2.png"
	if err := os.WriteFile(filepath.Join(wsDir, filepath.FromSlash(img1Rel)), makeTestPNGSized(t, 100, 70, color.RGBA{R: 50, G: 180, B: 110, A: 255}), 0o644); err != nil {
		t.Fatalf("write mock-1.png: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, filepath.FromSlash(img2Rel)), makeTestPNGSized(t, 100, 70, color.RGBA{R: 150, G: 80, B: 210, A: 255}), 0o644); err != nil {
		t.Fatalf("write mock-2.png: %v", err)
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

	rawAtts := []protocol.ContextAttachment{
		{Kind: protocol.ContextAttachmentFile, Path: img1Rel},
		{Kind: protocol.ContextAttachmentFile, Path: img2Rel},
		{Kind: protocol.ContextAttachmentFile, Path: "cmd/skeind/main.go"},
		{Kind: protocol.ContextAttachmentSession, Path: "sess-peer-42", Content: "Backend Auth Session"},
	}
	th.Messages = []*timelineMessage{
		{
			ID:             1203,
			MsgKey:         "u-mixed-atts",
			Role:           protocol.RoleUser,
			Attachments:    formatTimelineAttachmentChips(rawAtts, nil),
			RawAttachments: rawAtts,
			Content:        "Compare these two mockups against main.go and the backend session.",
			Done:           true,
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		b1, ok1 := tt.AccessByRole(ui.RoleButton, "mock-1.png")
		b2, ok2 := tt.AccessByRole(ui.RoleButton, "mock-2.png")
		return ok1 && ok2 && b1.Bounds.W == userBubbleGridTileW && b2.Bounds.W == userBubbleGridTileW
	}, "multi-image grid tiles rendered in user bubble")

	// Non-image attachments MUST remain rendered as pills alongside the image grid.
	for _, wantPill := range []string{"@main.go", "◈ @Backend Auth Session"} {
		if !tt.HasText(wantPill) {
			t.Fatalf("expected non-image pill %q alongside image previews; texts=%v", wantPill, tt.Texts())
		}
	}
	// Image attachments must NOT be duplicated as text pills when thumbnails loaded.
	if tt.HasText("@mock-1.png") || tt.HasText("@mock-2.png") {
		t.Fatalf("loaded image attachments must not duplicate as text pills; texts=%v", tt.Texts())
	}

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
