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

func TestExtractPromptAttachmentsRoleBoundariesAndDedup(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	hostID := app.resolveRolesHostID(th.HostID)
	app.offlineRoles = map[string][]protocol.ResolvedModelRole{
		hostID: {
			{
				Name:            protocol.BuiltinRoleDefault,
				Builtin:         true,
				Configured:      true,
				Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex"},
				EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.3-codex"},
				Available:       true,
			},
			{
				Name:            protocol.BuiltinRoleTask,
				Builtin:         true,
				Configured:      true,
				Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
				EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessDroid, Model: "deepseek-v4.1-flash-1017"},
				Available:       true,
				When:            "Routine subtasks",
			},
			{
				Name:            protocol.BuiltinRoleReview,
				Builtin:         true,
				Configured:      true,
				Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessOMP, Model: "anthropic/claude-sonnet-4-5", Effort: "high"},
				EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessOMP, Model: "anthropic/claude-sonnet-4-5", Effort: "high"},
				Available:       true,
				AccessMode:      protocol.AccessPlan,
			},
			{
				Name:            "offline_role",
				Builtin:         false,
				Configured:      true,
				Target:          protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.2-codex"},
				EffectiveTarget: protocol.ModelRoleTarget{Harness: protocol.HarnessCodex, Model: "gpt-5.2-codex"},
				Available:       false,
			},
		},
	}

	// Register files that share a prefix with role names plus a sibling session containing "@task" in its title.
	app.composerPickedFiles = map[string]bool{
		"task/foo.go": true,
		"task.go":     true,
		"task":        true,
	}
	if pg := app.activeProject(); pg != nil {
		pg.Threads = append(pg.Threads, &threadItem{
			ID:        "sess-sibling-role-text",
			ProjectID: pg.ID,
			HostID:    th.HostID,
			Title:     "Worker @review session",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
		})
	}

	// 1. Positive extraction + legacy @fast -> task alias + dedup + punctuation boundaries.
	atts := app.extractPromptAttachments(th, "@task: fix lint, ask @fast and (@review)，also ignore @default and @offline_role")
	var gotRoles []protocol.ContextAttachment
	var gotFiles []protocol.ContextAttachment
	for _, a := range atts {
		switch a.Kind {
		case protocol.ContextAttachmentRole:
			gotRoles = append(gotRoles, a)
		case protocol.ContextAttachmentFile:
			gotFiles = append(gotFiles, a)
		}
	}
	if len(gotRoles) != 2 {
		t.Fatalf("expected exactly 2 deduplicated roles (task, review), got %+v (all=%+v)", gotRoles, atts)
	}
	if gotRoles[0].Path != "task" || gotRoles[0].Content != "droid/deepseek-v4.1-flash-1017" {
		t.Fatalf("unexpected first role attachment: %+v", gotRoles[0])
	}
	if gotRoles[1].Path != "review" || gotRoles[1].Content != "omp/anthropic/claude-sonnet-4-5 · high" {
		t.Fatalf("unexpected second role attachment: %+v", gotRoles[1])
	}
	if len(gotFiles) != 0 {
		t.Fatalf("masked @task must not leak into @file match for file 'task', got %+v", gotFiles)
	}

	// 2. Strict false-positive guards: email, paths, bracketed session text, and '[' prefix.
	guardPrompt := "Mail a@task.com and dev@review, check @task/foo.go and @task.go, skip [@task], @[Worker @review session], and @[Unmatched @task title]"
	guardAtts := app.extractPromptAttachments(th, guardPrompt)
	for _, a := range guardAtts {
		if a.Kind == protocol.ContextAttachmentRole {
			t.Fatalf("false-positive role extracted from guard prompt: %+v (all=%+v)", a, guardAtts)
		}
	}
	wantFiles := map[string]bool{"task/foo.go": false, "task.go": false}
	sawSession := false
	for _, a := range guardAtts {
		if a.Kind == protocol.ContextAttachmentFile {
			if _, ok := wantFiles[a.Path]; ok {
				wantFiles[a.Path] = true
			}
		}
		if a.Kind == protocol.ContextAttachmentSession && a.Path == "sess-sibling-role-text" {
			sawSession = true
		}
	}
	if !sawSession || !wantFiles["task/foo.go"] || !wantFiles["task.go"] {
		t.Fatalf("expected session + file attachments intact alongside guard prompt; got %+v", guardAtts)
	}

	// 3. Draft mode (th == nil) extracts @role cleanly too.
	draftAtts := app.extractPromptAttachments(nil, "@fast run quick check")
	if len(draftAtts) != 1 || draftAtts[0].Kind != protocol.ContextAttachmentRole || draftAtts[0].Path != "task" {
		t.Fatalf("expected Draft Mode to extract @fast -> task role, got %+v", draftAtts)
	}
}

func TestUserBubbleRoleAttachmentChipAndNoFilePreviewOpen(t *testing.T) {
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

	roleAtt := protocol.ContextAttachment{
		Kind:    protocol.ContextAttachmentRole,
		Path:    "task",
		Content: "droid/deepseek-v4.1-flash-1017",
	}
	if isPreviewableImageAttachment(roleAtt) {
		t.Fatal("ContextAttachmentRole must never be treated as a previewable image attachment")
	}

	rawAtts := []protocol.ContextAttachment{
		roleAtt,
		{Kind: protocol.ContextAttachmentRole, Path: "review", Content: "omp/anthropic/claude-sonnet-4-5 · high"},
		{Kind: protocol.ContextAttachmentSession, Path: "sess-peer-42", Content: "Backend Auth Session"},
		{Kind: protocol.ContextAttachmentFile, Path: "cmd/skeind/main.go"},
	}
	chips := formatTimelineAttachmentChips(rawAtts, nil)
	if len(chips) != 4 || chips[0] != "@task" || chips[1] != "@review" || chips[2] != "◈ @Backend Auth Session" || chips[3] != "@main.go" {
		t.Fatalf("unexpected formatTimelineAttachmentChips output: %v", chips)
	}
	ctxChips := formatContextAttachmentChips(rawAtts)
	if len(ctxChips) != 4 || ctxChips[0] != "@task" || ctxChips[1] != "@review" {
		t.Fatalf("unexpected formatContextAttachmentChips output: %v", ctxChips)
	}

	th.Messages = []*timelineMessage{
		{
			ID:             1204,
			MsgKey:         "u-role-chips",
			Role:           protocol.RoleUser,
			Attachments:    chips,
			RawAttachments: rawAtts,
			Content:        "@task @review inspect the auth changes.",
			Done:           true,
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)
	for _, want := range []string{"@task", "@review", "◈ @Backend Auth Session", "@main.go"} {
		if !tt.HasText(want) {
			t.Fatalf("expected user bubble chip %q; texts=%v", want, tt.Texts())
		}
	}

	roleRect, ok := tt.Find("@task")
	if !ok || roleRect.W <= 0 || roleRect.H <= 0 {
		t.Fatalf("expected rendered @task role chip with non-zero bounds, ok=%v rect=%+v", ok, roleRect)
	}
	// Clicking the role chip must NEVER attempt to open a local file or artifact preview.
	tt.ClickAt(ui.Point{X: roleRect.X + roleRect.W/2, Y: roleRect.Y + roleRect.H/2})
	if app.previewOpen {
		t.Fatalf("clicking @role chip must not open artifact preview; previewPath=%q", app.previewPath)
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

func TestUserBubbleInlineBase64ClickPreviewCacheAndExpansionPersistence(t *testing.T) {
	pngBytes := makeTestPNGSized(t, 120, 80, color.RGBA{R: 70, G: 140, B: 220, A: 255})
	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	// 1. P1-6: cachedAttachmentSHA256 returns stable hash across repeated streaming reads.
	h1 := cachedAttachmentSHA256(dataURI)
	h2 := cachedAttachmentSHA256(dataURI)
	if h1 == ([32]byte{}) || h1 != h2 {
		t.Fatalf("expected deterministic non-zero cachedAttachmentSHA256, got h1=%x h2=%x", h1, h2)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	th.PendingApproval = nil

	// 2. P2-8: Clicking inline base64 user bubble image (Path == "") opens in-app preview!
	inlineAtt := protocol.ContextAttachment{
		Kind:    "image",
		Path:    "",
		Content: dataURI,
	}
	th.Messages = []*timelineMessage{
		{
			ID:             1301,
			MsgKey:         "u-inline-click",
			Role:           protocol.RoleUser,
			RawAttachments: []protocol.ContextAttachment{inlineAtt},
			Content:        "Inspect pasted screenshot",
			Done:           true,
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1380, 860)
	imgBtn, ok := tt.AccessByRole(ui.RoleButton, "image")
	if !ok {
		t.Fatalf("expected clickable RoleButton 'image' for inline base64 paste; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: imgBtn.Bounds.X + imgBtn.Bounds.W/2, Y: imgBtn.Bounds.Y + imgBtn.Bounds.H/2})
	if !app.previewOpen || app.previewImage == nil {
		t.Fatalf("clicking inline base64 user image must open in-app preview; open=%v img=%v", app.previewOpen, app.previewImage != nil)
	}
	app.previewOpen = false
	app.previewImage = nil
	app.notifyOverlay()

	// 3. P2-1: Expanding >8 user bubble image strip persists across unmount/remount!
	manyAtts := make([]protocol.ContextAttachment, 10)
	for i := range manyAtts {
		manyAtts[i] = protocol.ContextAttachment{
			Kind:    "image",
			Path:    "",
			Content: dataURI,
		}
	}
	msgMany := &timelineMessage{
		ID:             1302,
		MsgKey:         "u-many-imgs",
		Role:           protocol.RoleUser,
		RawAttachments: manyAtts,
		Content:        "Ten screenshots",
		Done:           true,
	}
	th.Messages = []*timelineMessage{msgMany}
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()

	moreBtn, ok := tt.AccessByRole(ui.RoleButton, "+2")
	if !ok {
		t.Fatalf("expected '+2' overflow button for 10 images; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: moreBtn.Bounds.X + moreBtn.Bounds.W/2, Y: moreBtn.Bounds.Y + moreBtn.Bounds.H/2})
	if !app.isUserAttachExpanded(1302) {
		t.Fatal("expected userAttachExpanded[1302] == true")
	}
	// Simulate virtual list unmount & remount.
	th.Messages = nil
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()
	th.Messages = []*timelineMessage{msgMany}
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()
	if _, stillHasMore := tt.AccessByRole(ui.RoleButton, "+2"); stillHasMore {
		t.Fatalf("expected >8 user image strip to stay expanded after unmount/remount")
	}
}
