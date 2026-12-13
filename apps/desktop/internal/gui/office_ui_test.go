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
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type officeMockPipeStream struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func (s *officeMockPipeStream) ReadFrame(_ context.Context) ([]byte, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(s.r, lenBuf[:]); err != nil {
		return nil, err
	}
	n := int(lenBuf[0])<<24 | int(lenBuf[1])<<16 | int(lenBuf[2])<<8 | int(lenBuf[3])
	buf := make([]byte, n)
	if _, err := io.ReadFull(s.r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func (s *officeMockPipeStream) WriteFrame(_ context.Context, payload []byte) error {
	n := len(payload)
	hdr := [4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	if _, err := s.w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := s.w.Write(payload)
	return err
}

func (s *officeMockPipeStream) Mode() protocol.TransportMode {
	return protocol.TransportLocal
}

func (s *officeMockPipeStream) Close() error {
	_ = s.w.Close()
	return s.r.Close()
}

type officeMockRPCServer struct {
	mu            sync.Mutex
	hostID        string
	project       protocol.Project
	session       protocol.Session
	artifacts     []protocol.ArtifactInfo
	backups       []protocol.WorkspaceBackupEntry
	memories      []protocol.MemoryRecord
	toolchain     protocol.OfficeToolchainReport
	stagedFiles   []string
	restoredIDs   []string
	sheetRequests []string
}

func (s *officeMockRPCServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *officeMockRPCServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &officeMockPipeStream{r: s2cR, w: c2sW}
	srv := &officeMockPipeStream{r: c2sR, w: s2cW}
	go s.serve(srv)
	return cli, nil
}

func (s *officeMockRPCServer) serve(st *officeMockPipeStream) {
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
				DaemonVersion: "0.1.0-office-test",
				HostID:        s.hostID,
				HostName:      "local",
				CurrentSeq:    1,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			sendOK(protocol.ReplayEventsResult{Events: nil, CurrentSeq: 1, HasMore: false})
		case protocol.MethodEventsSubscribe:
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			s.mu.Lock()
			proj := s.project
			s.mu.Unlock()
			sendOK([]protocol.Project{proj})
		case protocol.MethodSessionList:
			s.mu.Lock()
			sess := s.session
			s.mu.Unlock()
			sendOK([]protocol.Session{sess})
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		case protocol.MethodWorktreeList:
			sendOK([]protocol.WorktreeInfo{})
		case protocol.MethodWorkspaceArtifacts:
			s.mu.Lock()
			arts := append([]protocol.ArtifactInfo(nil), s.artifacts...)
			proj := s.project
			s.mu.Unlock()
			sendOK(protocol.WorkspaceArtifactsResult{
				ProjectID: proj.ID,
				RootPath:  proj.RootPath,
				Artifacts: arts,
			})
		case protocol.MethodWorkspacePreviewTable:
			var p protocol.WorkspacePreviewTableParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.sheetRequests = append(s.sheetRequests, p.Sheet)
			s.mu.Unlock()
			activeSheet := p.Sheet
			if activeSheet == "" {
				activeSheet = "Summary"
			}
			headers := []string{"Region", "Q1 Revenue"}
			rows := [][]string{{"APAC", "128000"}, {"EMEA", "96500"}}
			if activeSheet == "Details" {
				headers = []string{"SKU", "Units"}
				rows = [][]string{{"SKU-01", "420"}, {"SKU-02", "315"}}
			}
			sendOK(protocol.WorkspaceTablePreview{
				Path:        p.Path,
				Format:      "xlsx",
				Sheets:      []string{"Summary", "Details"},
				ActiveSheet: activeSheet,
				TotalRows:   len(rows),
				TotalCols:   len(headers),
				OffsetRow:   p.OffsetRow,
				Headers:     headers,
				Rows:        rows,
			})
		case protocol.MethodWorkspaceStageAttachment:
			var p protocol.WorkspaceStageAttachmentParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.stagedFiles = append(s.stagedFiles, p.FileName)
			s.mu.Unlock()
			sendOK(protocol.WorkspaceStageAttachmentResult{
				Path:         ".skein/inbox/" + p.FileName,
				RelativePath: ".skein/inbox/" + p.FileName,
				SizeBytes:    int64(len(p.DataBase64)),
				MimeType:     p.MimeType,
				Category:     protocol.ClassifyArtifactCategory(p.FileName),
				Summary:      "2 sheets · 45 rows",
			})
		case protocol.MethodWorkspaceBackups:
			s.mu.Lock()
			bks := append([]protocol.WorkspaceBackupEntry(nil), s.backups...)
			s.mu.Unlock()
			sendOK(protocol.WorkspaceBackupsResult{Backups: bks})
		case protocol.MethodWorkspaceRestoreBackup:
			var p protocol.WorkspaceRestoreBackupParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			s.restoredIDs = append(s.restoredIDs, p.BackupID)
			s.mu.Unlock()
			sendOK(protocol.WorkspaceRestoreBackupResult{
				RestoredPath: "reports/Q1 财务报表.xlsx",
				BackupID:     p.BackupID,
			})
		case protocol.MethodMemoryList:
			s.mu.Lock()
			recs := append([]protocol.MemoryRecord(nil), s.memories...)
			s.mu.Unlock()
			sendOK(map[string]any{"memories": recs})
		case protocol.MethodMemoryUpsert:
			var p protocol.MemoryUpsertParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			found := false
			for i := range s.memories {
				if s.memories[i].Scope == p.Scope && s.memories[i].Key == p.Key {
					s.memories[i].Content = p.Content
					found = true
					break
				}
			}
			if !found {
				s.memories = append(s.memories, protocol.MemoryRecord{
					ID:        "mem-" + p.Key,
					ProjectID: p.ProjectID,
					Scope:     p.Scope,
					Key:       p.Key,
					Content:   p.Content,
					UpdatedAt: time.Now().UTC(),
				})
			}
			s.mu.Unlock()
			sendOK(map[string]any{"ok": true})
		case protocol.MethodMemoryDelete:
			var p protocol.MemoryDeleteParams
			_ = json.Unmarshal(req.Params, &p)
			s.mu.Lock()
			next := s.memories[:0]
			for _, rec := range s.memories {
				if rec.Scope == p.Scope && rec.Key == p.Key {
					continue
				}
				next = append(next, rec)
			}
			s.memories = next
			s.mu.Unlock()
			sendOK(map[string]any{"deleted": true})
		case protocol.MethodDaemonOfficeToolchain:
			s.mu.Lock()
			tc := s.toolchain
			s.mu.Unlock()
			sendOK(tc)
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func makeTestPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: 40, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return buf.Bytes()
}

func waitOfficeCond(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestOfficePlainFolderOpenAdaptiveUIAndRightTabDefault(t *testing.T) {
	folderDir := t.TempDir()
	csvFile := filepath.Join(folderDir, "budget.csv")
	if err := os.WriteFile(csvFile, []byte("Item,Amount\nCloud,1200\nDesign,800\n"), 0o644); err != nil {
		t.Fatalf("write budget.csv: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Default Git repository uses Code defaults (Diff first) with zero manual profile toggle UI.
	gitProj := app.activeProject()
	if gitProj == nil || !gitProj.IsGit() || app.activeWorkspaceKind() != protocol.WorkspaceKindGit {
		t.Fatalf("expected default active workspace to be Git, got proj=%v kind=%q", gitProj, app.activeWorkspaceKind())
	}
	gitTabs := app.rightPanelTabsForActiveWorkspace()
	wantGitTabs := []int{rightTabDiff, rightTabFiles, rightTabPlan, rightTabArtifacts, rightTabOutline}
	if len(gitTabs) != len(wantGitTabs) {
		t.Fatalf("Git right panel tabs = %v, want %v", gitTabs, wantGitTabs)
	}
	for i := range wantGitTabs {
		if gitTabs[i] != wantGitTabs[i] {
			t.Fatalf("Git right panel tab[%d] = %d, want %d (all=%v)", i, gitTabs[i], wantGitTabs[i], gitTabs)
		}
	}
	if tt.HasText("Workspace Profile") {
		t.Fatalf("expected no manual Workspace Profile UI in header; texts=%v", tt.Texts())
	}
	if !tt.HasText("Wide Reading") {
		t.Fatalf("expected quiet Wide Reading toggle preserved in header; texts=%v", tt.Texts())
	}

	app.openProjectModal(false)
	tt.Frame()
	if tt.HasText("Workspace Profile") {
		t.Fatalf("expected no manual Workspace Profile selector in project modal; texts=%v", tt.Texts())
	}

	// Opening a non-Git plain folder succeeds without ProjectErrNotGitRepo!
	app.submitOpenProject(folderDir)
	tt.Frame()

	if app.IsProjectModalOpen() {
		t.Fatalf("expected plain folder open to close modal; err=%q", app.openProjModalErr)
	}
	pg := app.activeProject()
	if pg == nil {
		t.Fatal("expected active project after opening plain folder")
	}
	if pg.WorkspaceKind != protocol.WorkspaceKindFolder || pg.IsGit() {
		t.Fatalf("expected WorkspaceKindFolder, got kind=%q", pg.WorkspaceKind)
	}
	if pg.EffectiveWorkspaceKind() != protocol.WorkspaceKindFolder || app.activeWorkspaceKind() != protocol.WorkspaceKindFolder {
		t.Fatalf("expected plain folder EffectiveWorkspaceKind=folder, got pg=%q app=%q", pg.EffectiveWorkspaceKind(), app.activeWorkspaceKind())
	}

	// Default right panel tab switches to Artifacts for plain folder and hides empty Git Diff tab.
	if app.rightTab != rightTabArtifacts {
		t.Fatalf("expected rightTab=%d (Artifacts) for plain folder, got %d", rightTabArtifacts, app.rightTab)
	}
	folderTabs := app.rightPanelTabsForActiveWorkspace()
	wantFolderTabs := []int{rightTabArtifacts, rightTabFiles, rightTabOutline, rightTabPlan}
	if len(folderTabs) != len(wantFolderTabs) {
		t.Fatalf("Folder right panel tabs = %v, want %v", folderTabs, wantFolderTabs)
	}
	for i := range wantFolderTabs {
		if folderTabs[i] != wantFolderTabs[i] {
			t.Fatalf("Folder right panel tab[%d] = %d, want %d (all=%v)", i, folderTabs[i], wantFolderTabs[i], folderTabs)
		}
	}

	// Git Commit button must be hidden in non-Git Folder workspace even if a thread has diff stats.
	app.createNewThread(app.selectedProjIdx)
	if th := app.activeThread(); th != nil {
		th.Additions = 12
		th.Deletions = 3
	}
	app.notifyAll()
	tt.Frame()
	if tt.HasText("Commit") {
		t.Fatalf("expected Git Commit button hidden for non-Git folder workspace; texts=%v", tt.Texts())
	}

	// Opening Where popover on non-Git folder shows Folder Workspace menu + read-only Folder badge without worktree creation or manual profile selector.
	app.openWherePopover()
	tt.Frame()
	if !tt.HasText("Folder Workspace") || !tt.HasText("Folder") {
		t.Fatalf("expected Folder Workspace menu and Folder badge in Where popover; texts=%v", tt.Texts())
	}
	if tt.HasText("New isolated worktree") {
		t.Fatalf("expected Git worktree creation hidden for plain folder; texts=%v", tt.Texts())
	}
	if tt.HasText("Workspace Profile") {
		t.Fatalf("expected no manual Workspace Profile selector in Where popover; texts=%v", tt.Texts())
	}
	app.closeWherePopover()
	tt.Frame()

	// Switching back to the Git project automatically restores Diff default tab and Code tab order.
	app.focusProject(gitProj)
	tt.Frame()
	if app.activeWorkspaceKind() != protocol.WorkspaceKindGit || app.rightTab != rightTabDiff {
		t.Fatalf("expected Git project switch to restore kind=git and rightTab=%d, got kind=%q tab=%d",
			rightTabDiff, app.activeWorkspaceKind(), app.rightTab)
	}
}

func TestOfficeQuotedMentionWithSpacesAndCJK(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	app.diffFiles = append(app.diffFiles, protocol.DiffFileStat{
		Path:   "reports/2026年 Q1 报表.xlsx",
		Status: "A",
	})

	items := app.buildFileACItems(th, "2026")
	if len(items) == 0 {
		t.Fatal("expected autocomplete match for 2026年 Q1 报表.xlsx")
	}
	wantInsert := `@"reports/2026年 Q1 报表.xlsx" `
	if items[0].InsertText != wantInsert {
		t.Fatalf("InsertText = %q, want %q", items[0].InsertText, wantInsert)
	}

	atts := app.extractPromptAttachments(th, `请汇总 @"reports/2026年 Q1 报表.xlsx" 并对比 @PLAN.md 的目标`)
	var gotPaths []string
	for _, a := range atts {
		if a.Kind == protocol.ContextAttachmentFile {
			gotPaths = append(gotPaths, a.Path)
		}
	}
	if len(gotPaths) != 2 || gotPaths[0] != "reports/2026年 Q1 报表.xlsx" || gotPaths[1] != "PLAN.md" {
		t.Fatalf("unexpected extracted attachments: %+v", gotPaths)
	}
}

func TestOfficeComposerAttachmentsDropClipboardAndSubmitClear(t *testing.T) {
	wsDir := t.TempDir()
	sheetPath := filepath.Join(wsDir, "Q1 Summary.xlsx")
	if err := os.WriteFile(sheetPath, []byte("PK-mock-xlsx"), 0o644); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}
	imgPath := filepath.Join(wsDir, "chart.png")
	pngBytes := makeTestPNGBytes(t)
	if err := os.WriteFile(imgPath, pngBytes, 0o644); err != nil {
		t.Fatalf("write png: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
	}
	if th := app.activeThread(); th != nil {
		th.WorktreePath = wsDir
	}

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. OS File Drop attaches both workspace spreadsheet and multimodal image data-URI.
	app.handleDroppedLocalFiles([]string{sheetPath, imgPath})
	tt.Frame()
	if len(app.composerAttachments) != 2 {
		t.Fatalf("expected 2 pending composer attachments, got %d", len(app.composerAttachments))
	}
	if !strings.HasPrefix(app.composerAttachments[1].Content, "data:image/png;base64,") {
		t.Fatalf("expected PNG attachment to carry data URI, got %q", app.composerAttachments[1].Content)
	}
	if !tt.HasText("Q1 Summary.xlsx") || !tt.HasText("chart.png") {
		t.Fatalf("expected pending attachment chips rendered in composer; texts=%v", tt.Texts())
	}

	// 2. Clipboard HTML table paste inserts GFM Markdown table into composer.
	htmlTbl := `<table><tr><th>Region</th><th>Sales</th></tr><tr><td>APAC</td><td>100</td></tr></table>`
	if ok := app.pasteClipboardDataIntoComposer(nil, htmlTbl, ""); !ok {
		t.Fatal("expected HTML table clipboard paste to succeed")
	}
	if !strings.Contains(app.composerDraft, "| Region | Sales |") {
		t.Fatalf("expected Markdown table in composerDraft, got %q", app.composerDraft)
	}

	// 3. Clipboard TSV paste also converts to GFM Markdown table.
	app.composerDraft = ""
	if app.composerCtrl != nil && app.composerCtrl.buf != nil {
		app.composerCtrl.buf.SetText("")
	}
	if ok := app.pasteClipboardDataIntoComposer(nil, "", "Dept\tBudget\nR&D\t500\nOps\t200"); !ok {
		t.Fatal("expected TSV clipboard paste to succeed")
	}
	if !strings.Contains(app.composerDraft, "| Dept | Budget |") {
		t.Fatalf("expected TSV converted to Markdown table, got %q", app.composerDraft)
	}

	// 4. Clipboard PNG paste attaches screenshot.
	if ok := app.pasteClipboardDataIntoComposer(pngBytes, "", ""); !ok {
		t.Fatal("expected PNG clipboard paste to succeed")
	}
	if len(app.composerAttachments) != 3 {
		t.Fatalf("expected 3 attachments after clipboard PNG paste, got %d", len(app.composerAttachments))
	}

	// 5. Submit merges pending attachments and clears app.composerAttachments.
	th := app.activeThread()
	beforeMsgs := len(th.Messages)
	app.submitPrompt()
	tt.Frame()
	if len(app.composerAttachments) != 0 {
		t.Fatalf("expected composerAttachments cleared on submit, got %d", len(app.composerAttachments))
	}
	if len(th.Messages) <= beforeMsgs {
		t.Fatalf("expected user message appended on submit")
	}
}

func TestOfficeLivePoolArtifactsPreviewBackupsMemoriesToolchainAndHygiene(t *testing.T) {
	wsDir := t.TempDir()
	srv := &officeMockRPCServer{
		hostID: "host-local",
		project: protocol.Project{
			ID:            "proj-office",
			HostID:        "host-local",
			Name:          "Finance Q1",
			RootPath:      wsDir,
			WorkspaceKind: protocol.WorkspaceKindFolder,
		},
		session: protocol.Session{
			ID:         "sess-office-1",
			HostID:     "host-local",
			ProjectID:  "proj-office",
			Title:      "Q1 Revenue Analysis",
			Harness:    protocol.HarnessOMP,
			Status:     protocol.SessionIdle,
			AccessMode: protocol.AccessAsk,
		},
		artifacts: []protocol.ArtifactInfo{
			{
				Path:           "reports/Q1 财务报表.xlsx",
				Name:           "Q1 财务报表.xlsx",
				Category:       protocol.ArtifactCategorySpreadsheet,
				SizeBytes:      48200,
				ModifiedAt:     time.Now().Add(-5 * time.Minute),
				HasBackup:      true,
				LatestBackupID: "bk-001",
				Previewable:    true,
			},
			{
				Path:        "reports/summary.pdf",
				Name:        "summary.pdf",
				Category:    protocol.ArtifactCategoryPDF,
				SizeBytes:   124000,
				ModifiedAt:  time.Now().Add(-2 * time.Minute),
				Previewable: false,
			},
		},
		backups: []protocol.WorkspaceBackupEntry{
			{
				ID:           "bk-001",
				OriginalPath: "reports/Q1 财务报表.xlsx",
				BackupPath:   ".skein/backups/bk-001.xlsx",
				SizeBytes:    47900,
				CreatedAt:    time.Now().Add(-10 * time.Minute),
				Reason:       "auto_before_overwrite",
			},
		},
		memories: []protocol.MemoryRecord{
			{
				ID:        "mem-1",
				ProjectID: "proj-office",
				Scope:     "office",
				Key:       "currency-rule",
				Content:   "Always format RMB with two decimals.",
				UpdatedAt: time.Now().UTC(),
			},
		},
		toolchain: protocol.OfficeToolchainReport{
			CheckedAt:       time.Now().UTC(),
			PythonAvailable: true,
			PythonVersion:   "Python 3.12.3",
			Tools: []protocol.OfficeToolStatus{
				{Name: "openpyxl", Kind: "python_pkg", Available: true, Version: "3.1.5"},
				{Name: "pandoc", Kind: "binary", Available: false, InstallHint: "winget install JohnMacFarlane.Pandoc"},
			},
		},
	}

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-local",
		Name:    "local",
		Mode:    protocol.TransportLocal,
		Address: "127.0.0.1",
	}, "tok-test"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(context.Background(), "host-local"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListProjects(context.Background(), "host-local"); err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := pool.ListSessions(context.Background(), "host-local", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	var savedCSVName string
	var savedCSVBytes []byte
	var openedSystemPath string
	cfgMgr, _, _ := config.NewManager(t.TempDir())

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
		ConfigMgr:     cfgMgr,
		SystemOpenLauncher: func(path string) error {
			openedSystemPath = path
			return nil
		},
		SaveBytesFunc: func(defaultName string, data []byte) (string, error) {
			savedCSVName = defaultName
			savedCSVBytes = append([]byte(nil), data...)
			return filepath.Join(wsDir, defaultName), nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1440, 900)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return len(app.projects) == 1 && app.activeThread() != nil
	}, "live pool project and session sync")

	// 1. Plain folder workspace automatically defaults to Artifacts tab and lists workspace deliverables.
	if app.rightTab != rightTabArtifacts {
		t.Fatalf("expected live pool plain folder project to default to rightTabArtifacts (%d), got %d", rightTabArtifacts, app.rightTab)
	}
	app.setRightTab(rightTabArtifacts)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Q1 财务报表.xlsx") && tt.HasText("summary.pdf")
	}, "artifacts list loaded")

	// 2. Open Backups drawer and click Restore -> triggers RestoreWorkspaceBackup RPC!
	if err := tt.Click("Backups"); err != nil {
		t.Fatalf("click Backups: %v", err)
	}
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Restore")
	}, "backups drawer loaded")
	if err := tt.Click("Restore"); err != nil {
		t.Fatalf("click Restore: %v", err)
	}
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.restoredIDs) == 1 && srv.restoredIDs[0] == "bk-001"
	}, "backup restore RPC completed")

	// 3. Click Preview on XLSX artifact -> native grid renders + sheet switch + Copy Excel TSV + Export CSV UTF-8 BOM.
	if err := tt.Click("Preview"); err != nil {
		t.Fatalf("click Preview: %v", err)
	}
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("APAC") && tt.HasText("128000") && tt.HasText("Details")
	}, "XLSX preview table loaded")

	// Copy Excel (TSV)
	if err := tt.Click("Copy Excel"); err != nil {
		t.Fatalf("click Copy Excel: %v", err)
	}
	if !strings.Contains(app.fallbackClipboard, "Region\tQ1 Revenue\nAPAC\t128000") {
		t.Fatalf("unexpected TSV clipboard content: %q", app.fallbackClipboard)
	}

	// Export CSV (UTF-8 BOM)
	if err := tt.Click("Export CSV"); err != nil {
		t.Fatalf("click Export CSV: %v", err)
	}
	if savedCSVName == "" || !bytes.HasPrefix(savedCSVBytes, []byte("\xEF\xBB\xBF")) || !strings.Contains(string(savedCSVBytes), "APAC,128000") {
		t.Fatalf("unexpected CSV export name=%q data=%q", savedCSVName, string(savedCSVBytes))
	}

	// Switch sheet to "Details"
	if err := tt.Click("Details"); err != nil {
		t.Fatalf("click Details sheet tab: %v", err)
	}
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("SKU-01") && tt.HasText("420")
	}, "second sheet loaded")

	// Open in System App
	if err := tt.Click("Open in App"); err != nil {
		t.Fatalf("click Open in App: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(openedSystemPath), "reports/Q1 财务报表.xlsx") {
		t.Fatalf("expected system open path for XLSX, got %q", openedSystemPath)
	}

	// 4. Settings -> General: Wide Reading toggle, Office Approval/Backup toggles, and Toolchain probe.
	app.openSettings(settingsPageGeneral)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("openpyxl") && tt.HasText("pandoc") && tt.HasText("Copy Install Hint")
	}, "office toolchain diagnostics loaded in Settings -> General")

	app.setWideReadingPreference(true)
	app.setAutoApproveSafeOfficePreference(true)
	app.setBackupBeforeOfficeOverwritePreference(false)
	tt.Frame()
	if !app.wideReading || !app.autoApproveSafeOfficeCommands || app.backupBeforeOfficeOverwrite {
		t.Fatalf("expected office config preferences updated: wide=%v approve=%v backup=%v",
			app.wideReading, app.autoApproveSafeOfficeCommands, app.backupBeforeOfficeOverwrite)
	}

	// 5. Settings -> Projects: read-only Folder kind badge + Memories CRUD (no manual Workspace Profile control).
	app.selectSettingsPage(settingsPageProjects)
	tt.Frame()
	if !tt.HasText("Folder") {
		t.Fatalf("expected read-only Folder workspace kind badge on Settings -> Projects; texts=%v", tt.Texts())
	}
	if tt.HasText("Workspace Profile") {
		t.Fatalf("expected no manual Workspace Profile control on Settings -> Projects; texts=%v", tt.Texts())
	}
	if !tt.HasText("Memories & Templates") {
		t.Fatalf("expected Memories & Templates button on Settings -> Projects; texts=%v", tt.Texts())
	}
	if err := tt.Click("Memories & Templates"); err != nil {
		t.Fatalf("click Memories & Templates: %v", err)
	}
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("currency-rule")
	}, "project memories loaded")

	ensureString(&app.memoryKeyDraft).Set("report-tone")
	ensureString(&app.memoryContentDraft).Set("Concise executive bullet points")
	app.memoryScopeChoice = "template"
	app.saveProjectMemory("proj-office")
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return tt.HasText("report-tone")
	}, "new project memory saved and listed")

	app.deleteProjectMemory("proj-office", "office", "currency-rule")
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		recs := app.projectMemories["proj-office"]
		return len(recs) == 1 && recs[0].Key == "report-tone" && !tt.HasText("Always format RMB")
	}, "project memory deleted")

	app.closeSettings()
	tt.Frame()

	// 6. Zero reactive hygiene violations across all office views!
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

func TestOfficeAssistantExportOutlineAndMarkdownLoadImage(t *testing.T) {
	wsDir := t.TempDir()
	imgSubDir := filepath.Join(wsDir, "charts")
	if err := os.MkdirAll(imgSubDir, 0o755); err != nil {
		t.Fatalf("mkdir charts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(imgSubDir, "rev.png"), makeTestPNGBytes(t), 0o644); err != nil {
		t.Fatalf("write rev.png: %v", err)
	}

	// Outside file to verify path traversal rejection.
	outsideFile := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outsideFile, makeTestPNGBytes(t), 0o644); err != nil {
		t.Fatalf("write outside png: %v", err)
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
			ID:      801,
			MsgKey:  "off-u1",
			Role:    protocol.RoleUser,
			Content: "Generate Q1 report",
			Done:    true,
		},
		{
			ID:      802,
			MsgKey:  "off-a1",
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Done:    true,
			Content: "# Executive Summary\n\n**Strong growth** across regions.\n\n## Regional Breakdown\n\n| Region | Revenue |\n| --- | --- |\n| APAC | 128000 |\n| EMEA | 96500 |\n",
		},
	}
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1440, 900)

	// 1. Assistant footer renders Copy MD, Copy Text, Copy Table, Save .md, and Outline pills.
	for _, want := range []string{"Copy MD", "Copy Text", "Copy Table", "Save .md", "Outline"} {
		if !tt.HasText(want) {
			t.Fatalf("missing assistant export pill %q; texts=%v", want, tt.Texts())
		}
	}

	// Copy Text strips Markdown formatting cleanly.
	if err := tt.Click("Copy Text"); err != nil {
		t.Fatalf("click Copy Text: %v", err)
	}
	if strings.Contains(app.fallbackClipboard, "**Strong") || !strings.Contains(app.fallbackClipboard, "Strong growth") {
		t.Fatalf("expected stripped plain text in clipboard, got %q", app.fallbackClipboard)
	}

	// Copy Table copies TSV directly.
	if err := tt.Click("Copy Table"); err != nil {
		t.Fatalf("click Copy Table: %v", err)
	}
	if !strings.Contains(app.fallbackClipboard, "Region\tRevenue\nAPAC\t128000") {
		t.Fatalf("expected TSV table in clipboard, got %q", app.fallbackClipboard)
	}

	// Outline pill opens right panel Outline tab with H1 & H2 headings!
	if err := tt.Click("Outline"); err != nil {
		t.Fatalf("click Outline: %v", err)
	}
	if !app.rightPanelOpen || app.rightTab != rightTabOutline {
		t.Fatalf("expected right panel opened on Outline tab (%d), got open=%v tab=%d", rightTabOutline, app.rightPanelOpen, app.rightTab)
	}
	if !tt.HasText("Document Outline") || !tt.HasText("Executive Summary") || !tt.HasText("Regional Breakdown") {
		t.Fatalf("expected outline headings rendered; texts=%v", tt.Texts())
	}

	// 2. Markdown LoadImage decodes local workspace PNG, caches it, and rejects traversal + external HTTP.
	imgSrc, err := app.loadMarkdownImage("charts/rev.png")
	if err != nil || imgSrc == nil {
		t.Fatalf("expected local workspace PNG decoded, got img=%v err=%v", imgSrc, err)
	}
	if _, err := app.loadMarkdownImage("https://example.com/tracker.png"); err == nil {
		t.Fatal("expected external HTTP image URL rejected")
	}
	if _, err := app.loadMarkdownImage("../secret.png"); err == nil {
		t.Fatal("expected relative path traversal rejected")
	}
	if _, err := app.loadMarkdownImage(outsideFile); err == nil {
		t.Fatal("expected outside-workspace absolute image path rejected")
	}

	// 3. Verify workspace-kind-driven diff ordering: Folder ranks deliverables Core, Git ranks source files Core.
	sampleFiles := []protocol.DiffFileStat{
		{Path: "internal/daemon/server.go", Status: "M"},
		{Path: "reports/Q1.xlsx", Status: "A"},
		{Path: "reports/deck.pptx", Status: "M"},
	}
	folderOrdered := OrderDiffFilesForWorkspace(sampleFiles, string(DiffOrderSmart), protocol.WorkspaceKindFolder)
	if len(folderOrdered) != 3 || folderOrdered[0].Stat.Path != "reports/Q1.xlsx" || folderOrdered[0].Importance != DiffImportanceCore {
		t.Fatalf("expected XLSX deliverable ranked Core first in folder workspace, got %+v", folderOrdered)
	}
	gitOrdered := OrderDiffFilesForWorkspace(sampleFiles, string(DiffOrderSmart), protocol.WorkspaceKindGit)
	if len(gitOrdered) != 3 || gitOrdered[0].Stat.Path != "internal/daemon/server.go" || gitOrdered[0].Importance != DiffImportanceCore {
		t.Fatalf("expected Go source file ranked Core first in Git workspace, got %+v", gitOrdered)
	}

	// Ensure base64 import stays verified on image data encoding path.
	if encoded := base64.StdEncoding.EncodeToString(makeTestPNGBytes(t)); encoded == "" {
		t.Fatal("unexpected empty base64")
	}
}
