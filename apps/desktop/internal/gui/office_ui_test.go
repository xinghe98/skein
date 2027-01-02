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

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

type officeMockPipeStream struct {
	r       *io.PipeReader
	w       *io.PipeWriter
	writeMu sync.Mutex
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
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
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
	stageHook     func(fileName string)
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
			hook := s.stageHook
			s.mu.Unlock()
			go func(id json.RawMessage, params protocol.WorkspaceStageAttachmentParams) {
				if hook != nil {
					hook(params.FileName)
				}
				resp, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      id,
					"result": protocol.WorkspaceStageAttachmentResult{
						Path:         ".skein/inbox/" + params.FileName,
						RelativePath: ".skein/inbox/" + params.FileName,
						SizeBytes:    int64(len(params.DataBase64)),
						MimeType:     params.MimeType,
						Category:     protocol.ClassifyArtifactCategory(params.FileName),
						Summary:      "2 sheets · 45 rows",
					},
				})
				_ = st.WriteFrame(context.Background(), resp)
			}(req.ID, p)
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
	return makeTestPNGWithColor(t, color.RGBA{R: 40, G: 120, B: 220, A: 255})
}

func makeTestPNGWithColor(t *testing.T, col color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, col)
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

	// Default right panel tab switches to Artifacts for plain folder and hides both Git Diff and Files tabs.
	if app.rightTab != rightTabArtifacts {
		t.Fatalf("expected rightTab=%d (Artifacts) for plain folder, got %d", rightTabArtifacts, app.rightTab)
	}
	folderTabs := app.rightPanelTabsForActiveWorkspace()
	wantFolderTabs := []int{rightTabArtifacts, rightTabOutline, rightTabPlan}
	if len(folderTabs) != len(wantFolderTabs) {
		t.Fatalf("Folder right panel tabs = %v, want %v", folderTabs, wantFolderTabs)
	}
	for i := range wantFolderTabs {
		if folderTabs[i] != wantFolderTabs[i] {
			t.Fatalf("Folder right panel tab[%d] = %d, want %d (all=%v)", i, folderTabs[i], wantFolderTabs[i], folderTabs)
		}
	}
	// Even if app.diffFiles were populated, neither Diff nor Files tab appears on a non-Git folder.
	app.diffFiles = []protocol.DiffFileStat{{Path: "budget.csv", Status: "M", Additions: 4, Deletions: 1}}
	folderTabsWithDiff := app.rightPanelTabsForActiveWorkspace()
	if len(folderTabsWithDiff) != len(wantFolderTabs) {
		t.Fatalf("Folder right panel tabs with diffFiles = %v, want %v", folderTabsWithDiff, wantFolderTabs)
	}
	for i := range wantFolderTabs {
		if folderTabsWithDiff[i] != wantFolderTabs[i] {
			t.Fatalf("Folder right panel tab[%d] with diffFiles = %d, want %d (all=%v)", i, folderTabsWithDiff[i], wantFolderTabs[i], folderTabsWithDiff)
		}
	}
	app.diffFiles = nil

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

func TestOfficeMultiImageBatchUploadDisambiguationAndPicker(t *testing.T) {
	wsDir := t.TempDir()
	extDirA := t.TempDir()
	extDirB := t.TempDir()

	imgA := filepath.Join(extDirA, "image.png")
	imgB := filepath.Join(extDirB, "image.png")
	imgC := filepath.Join(extDirA, "diagram.webp")

	pngA := makeTestPNGWithColor(t, color.RGBA{R: 220, G: 60, B: 60, A: 255})
	pngB := makeTestPNGWithColor(t, color.RGBA{R: 60, G: 200, B: 90, A: 255})
	webpC := []byte("RIFF\x10\x00\x00\x00WEBPVP8 \x04\x00\x00\x00\x00\x00\x00\x00")
	if err := os.WriteFile(imgA, pngA, 0o644); err != nil {
		t.Fatalf("write imgA: %v", err)
	}
	if err := os.WriteFile(imgB, pngB, 0o644); err != nil {
		t.Fatalf("write imgB: %v", err)
	}
	if err := os.WriteFile(imgC, webpC, 0o644); err != nil {
		t.Fatalf("write imgC: %v", err)
	}

	var pickedOpts mygo.OpenDialogOptions
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		FilePickerFunc: func(_ context.Context, opts mygo.OpenDialogOptions) ([]string, error) {
			pickedOpts = opts
			return []string{imgA, imgB, imgC}, nil
		},
	})
	defer app.Close()

	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
	}
	if th := app.activeThread(); th != nil {
		th.WorktreePath = wsDir
		th.PendingApproval = nil
	}

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Open '+' attach menu and verify "Upload Images…" appears alongside "Attach Files…".
	attachBtn, ok := tt.AccessByRole(ui.RoleButton, "Attach or insert")
	if !ok {
		t.Fatalf("missing composer attach '+' button; texts=%v", tt.Texts())
	}
	tt.ClickAt(ui.Point{X: attachBtn.Bounds.X + attachBtn.Bounds.W/2, Y: attachBtn.Bounds.Y + attachBtn.Bounds.H/2})
	if !tt.HasText("Upload Images…") || !tt.HasText("Attach Files…") {
		t.Fatalf("expected both Upload Images… and Attach Files… in attach menu; texts=%v", tt.Texts())
	}

	// Click "Upload Images…" -> invokes native picker with Multiple=true and image filters.
	if err := tt.Click("Upload Images…"); err != nil {
		t.Fatalf("click Upload Images…: %v", err)
	}
	if !pickedOpts.Multiple {
		t.Fatal("expected openComposerImagePicker to set Multiple=true")
	}
	if len(pickedOpts.Filters) == 0 || len(pickedOpts.Filters[0].Extensions) < 5 {
		t.Fatalf("expected image FileFilter extensions, got %+v", pickedOpts.Filters)
	}

	// All 3 images must be attached with disambiguated keys ("image.png", "image-2.png", "diagram.webp").
	if len(app.composerAttachments) != 3 {
		t.Fatalf("expected 3 attachments, got %d: %+v", len(app.composerAttachments), app.composerAttachments)
	}
	gotPaths := []string{
		app.composerAttachments[0].Path,
		app.composerAttachments[1].Path,
		app.composerAttachments[2].Path,
	}
	wantPaths := []string{"image.png", "image-2.png", "diagram.webp"}
	for i := range wantPaths {
		if gotPaths[i] != wantPaths[i] {
			t.Fatalf("attachment[%d].Path = %q, want %q (all=%v)", i, gotPaths[i], wantPaths[i], gotPaths)
		}
		if !strings.HasPrefix(app.composerAttachments[i].Content, "data:image/") {
			t.Fatalf("attachment[%d] expected data:image/ URI, got %q", i, app.composerAttachments[i].Content)
		}
	}
	if app.composerAttachments[0].Content == app.composerAttachments[1].Content {
		t.Fatal("distinct image.png files must retain their own distinct image bytes")
	}
	if app.toastText != "Attached 3 files" {
		t.Fatalf("expected batch toast 'Attached 3 files', got %q", app.toastText)
	}
	for _, wantChip := range wantPaths {
		if !tt.HasText(wantChip) {
			t.Fatalf("expected chip %q rendered in composer; texts=%v", wantChip, tt.Texts())
		}
	}

	// Re-dropping the exact same imgA must be idempotent (no duplicate).
	app.handleDroppedLocalFiles([]string{imgA})
	tt.Frame()
	if len(app.composerAttachments) != 3 {
		t.Fatalf("re-dropping exact same image should stay at 3 attachments, got %d", len(app.composerAttachments))
	}

	// Removing "image.png" removes ONLY "image.png", keeping "image-2.png" and "diagram.webp".
	app.removeComposerAttachment("image.png")
	tt.Frame()
	if len(app.composerAttachments) != 2 || app.composerAttachments[0].Path != "image-2.png" || app.composerAttachments[1].Path != "diagram.webp" {
		t.Fatalf("expected only image.png removed, got %+v", app.composerAttachments)
	}

	// Re-attach imgA (now takes free "image.png" slot again) -> single-file toast shown -> submit sends all 3!
	app.handleDroppedLocalFiles([]string{imgA})
	tt.Frame()
	if app.toastText != "Attached image.png" {
		t.Fatalf("expected single-file toast 'Attached image.png', got %q", app.toastText)
	}
	if len(app.composerAttachments) != 3 {
		t.Fatalf("expected 3 attachments before submit, got %d", len(app.composerAttachments))
	}

	th := app.activeThread()
	beforeMsgs := len(th.Messages)
	app.submitPrompt()
	tt.Frame()
	if len(app.composerAttachments) != 0 {
		t.Fatalf("expected composerAttachments cleared on submit, got %d", len(app.composerAttachments))
	}
	var submittedUser *timelineMessage
	for i := beforeMsgs; i < len(th.Messages); i++ {
		if th.Messages[i].Role == protocol.RoleUser {
			submittedUser = th.Messages[i]
			break
		}
	}
	if submittedUser == nil || len(submittedUser.RawAttachments) != 3 {
		t.Fatalf("expected submitted user message with all 3 attachments, got %+v", submittedUser)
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

func TestOfficeMultiImageClipboardPasteFrozenSecondAndTransferData(t *testing.T) {
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()
	if th := app.activeThread(); th != nil {
		th.PendingApproval = nil
	}

	tt := ui.NewTester(app.View, 1380, 860)

	png1 := makeTestPNGWithColor(t, color.RGBA{R: 250, G: 50, B: 50, A: 255})
	png2 := makeTestPNGWithColor(t, color.RGBA{R: 50, G: 250, B: 50, A: 255})
	png3 := makeTestPNGWithColor(t, color.RGBA{R: 50, G: 50, B: 250, A: 255})
	png4 := makeTestPNGWithColor(t, color.RGBA{R: 240, G: 200, B: 40, A: 255})

	// 1. Real multi-item transfer.Data on MyGo clipboard: 2 PNG items in a single paste.
	multiImgData := transfer.New(
		transfer.NewItem(transfer.Bytes(transfer.PNG, png1)),
		transfer.NewItem(transfer.Bytes(transfer.PNG, png2)),
	)
	app.uiCtx.Clipboard().SetData(multiImgData)
	app.pasteOfficeClipboardIntoComposer()
	tt.Frame()

	if len(app.composerAttachments) != 2 {
		t.Fatalf("expected 2 attachments from multi-item clipboard paste, got %d", len(app.composerAttachments))
	}
	if app.toastText != "Attached 2 clipboard images." {
		t.Fatalf("expected multi-image clipboard toast, got %q", app.toastText)
	}

	// 2. Two consecutive clipboard pastes in the exact same frozen second -> zero overwrites!
	app.uiCtx.Clipboard().SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, png3))))
	app.pasteOfficeClipboardIntoComposer()
	app.uiCtx.Clipboard().SetData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, png4))))
	app.pasteOfficeClipboardIntoComposer()
	tt.Frame()

	if len(app.composerAttachments) != 4 {
		t.Fatalf("expected 4 unique clipboard images in same frozen second, got %d", len(app.composerAttachments))
	}
	seenNames := make(map[string]bool)
	seenContents := make(map[string]bool)
	for _, att := range app.composerAttachments {
		if seenNames[att.Path] {
			t.Fatalf("duplicate screenshot name %q in %+v", att.Path, app.composerAttachments)
		}
		if seenContents[att.Content] {
			t.Fatalf("duplicate screenshot content for %q", att.Path)
		}
		seenNames[att.Path] = true
		seenContents[att.Content] = true
	}
	if !strings.HasSuffix(app.composerAttachments[1].Path, "-2.png") ||
		!strings.HasSuffix(app.composerAttachments[2].Path, "-3.png") ||
		!strings.HasSuffix(app.composerAttachments[3].Path, "-4.png") {
		t.Fatalf("expected -2/-3/-4 disambiguated screenshot names, got %q, %q, %q, %q",
			app.composerAttachments[0].Path, app.composerAttachments[1].Path,
			app.composerAttachments[2].Path, app.composerAttachments[3].Path)
	}

	// 3. Oversized item in batch shows error without dropping valid sibling image.
	oversized := make([]byte, composerMaxAttachmentBytes+1)
	png5 := makeTestPNGWithColor(t, color.RGBA{R: 180, G: 80, B: 220, A: 255})
	attached := app.attachClipboardImages([][]byte{oversized, png5})
	if attached != 1 || len(app.composerAttachments) != 5 {
		t.Fatalf("expected valid image attached despite oversized sibling; attached=%d total=%d", attached, len(app.composerAttachments))
	}

	// 4. Real transfer.FileData on MyGo clipboard is read cleanly by readClipboardPastePayload.
	tmpDir := t.TempDir()
	f1 := filepath.Join(tmpDir, "a.png")
	f2 := filepath.Join(tmpDir, "b.png")
	if err := os.WriteFile(f1, png1, 0o644); err != nil {
		t.Fatalf("write f1: %v", err)
	}
	if err := os.WriteFile(f2, png2, 0o644); err != nil {
		t.Fatalf("write f2: %v", err)
	}
	fileData, err := transfer.FileData(f1, f2)
	if err != nil {
		t.Fatalf("transfer.FileData: %v", err)
	}
	app.uiCtx.Clipboard().SetData(fileData)
	gotPayload := app.readClipboardPastePayload(false)
	if len(gotPayload.Files) != 2 {
		t.Fatalf("expected 2 files from transfer.FileData clipboard, got %+v", gotPayload.Files)
	}
}

func TestOfficeDirectCtrlVPasteInStandardVimAndRootFocus(t *testing.T) {
	wsDir := t.TempDir()
	extDir := t.TempDir()
	imgFile1 := filepath.Join(extDir, "snap-1.png")
	imgFile2 := filepath.Join(extDir, "snap-2.png")
	png1 := makeTestPNGWithColor(t, color.RGBA{R: 25, G: 110, B: 220, A: 255})
	png2 := makeTestPNGWithColor(t, color.RGBA{R: 220, G: 110, B: 25, A: 255})
	png3 := makeTestPNGWithColor(t, color.RGBA{R: 90, G: 210, B: 90, A: 255})
	png4 := makeTestPNGWithColor(t, color.RGBA{R: 190, G: 60, B: 200, A: 255})
	png5 := makeTestPNGWithColor(t, color.RGBA{R: 40, G: 190, B: 190, A: 255})
	if err := os.WriteFile(imgFile1, png1, 0o644); err != nil {
		t.Fatalf("write snap-1.png: %v", err)
	}
	if err := os.WriteFile(imgFile2, png2, 0o644); err != nil {
		t.Fatalf("write snap-2.png: %v", err)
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
		th.PendingApproval = nil
	}

	tt := ui.NewTester(app.View, 1380, 860)

	// --- A. Standard mode (Vim OFF) with Composer focused ---
	app.applyVimMode(false)
	tt.Frame()

	// A1. Ctrl+V / Cmd+V with clipboard PNG attaches image directly and inserts [Image #1] at cursor.
	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{png1}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 1 || app.ComposerDraft() != "[Image #1] " {
		t.Fatalf("Standard Ctrl+V PNG: expected 1 attachment and '[Image #1] ' draft, got atts=%d draft=%q",
			len(app.composerAttachments), app.ComposerDraft())
	}
	if app.toastText != "Attached clipboard screenshot." {
		t.Fatalf("Standard Ctrl+V PNG toast = %q, want screenshot toast", app.toastText)
	}

	// A2. Ctrl+V / Cmd+V with multiple copied image files attaches all copied files and inserts [Image #2] [Image #3] at cursor.
	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Files: []string{imgFile1, imgFile2}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 3 || app.ComposerDraft() != "[Image #1] [Image #2] [Image #3] " {
		t.Fatalf("Standard Ctrl+V Files: expected 3 attachments and '[Image #1] [Image #2] [Image #3] ' draft, got atts=%d draft=%q",
			len(app.composerAttachments), app.ComposerDraft())
	}
	if app.toastText != "Attached 2 files" {
		t.Fatalf("Standard Ctrl+V Files toast = %q, want 'Attached 2 files'", app.toastText)
	}

	// A3. Ctrl+V / Cmd+V with Excel HTML table + preview PNG converts to Markdown table instead of attaching bitmap!
	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{
			Images: [][]byte{png3},
			HTML:   `<table><tr><th>Item</th><th>Qty</th></tr><tr><td>GPU</td><td>8</td></tr></table>`,
		}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 3 {
		t.Fatalf("Excel HTML+PNG paste must not attach blurry bitmap; got %d attachments", len(app.composerAttachments))
	}
	if !strings.Contains(app.ComposerDraft(), "| Item | Qty |") {
		t.Fatalf("expected Markdown table in draft, got %q", app.ComposerDraft())
	}
	if app.toastText != "Pasted spreadsheet table as Markdown." {
		t.Fatalf("expected table paste toast, got %q", app.toastText)
	}

	// A4. Ctrl+V / Cmd+V with plain text ONLY must NOT intercept and must paste text normally with ZERO warning toast!
	app.composerDraft = ""
	app.syncComposerFromDraft()
	app.toastText = ""
	app.clipboardPasteReader = nil
	tt.SetClipboard("plain standard paste")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if app.ComposerDraft() != "plain standard paste" {
		t.Fatalf("Standard plain-text Ctrl+V draft = %q, want %q", app.ComposerDraft(), "plain standard paste")
	}
	if len(app.composerAttachments) != 3 {
		t.Fatalf("Standard plain-text Ctrl+V must not add attachments, got %d", len(app.composerAttachments))
	}
	if app.toastText != "" {
		t.Fatalf("Standard plain-text Ctrl+V must show zero warning toast, got %q", app.toastText)
	}

	// --- B. Standard mode with Workspace Root / Timeline focus (composer NOT focused) ---
	app.blurWorkspaceRootFocus(vim.CtxTimeline)
	tt.Frame()
	app.toastText = ""
	tt.SetClipboard("root plain text")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 3 || app.toastText != "" {
		t.Fatalf("Standard root plain-text Ctrl+V must be a silent no-op, got atts=%d toast=%q",
			len(app.composerAttachments), app.toastText)
	}

	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{png3}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 4 {
		t.Fatalf("Standard root Ctrl+V PNG expected 4 attachments, got %d", len(app.composerAttachments))
	}
	if app.vim.Context() != vim.CtxComposer {
		t.Fatalf("Standard root Ctrl+V PNG expected composer focused, got ctx=%s", app.vim.Context())
	}

	// --- C. Vim Insert mode ---
	app.applyVimMode(true)
	app.composerDraft = ""
	app.syncComposerFromDraft()
	app.enterComposerInsert("i")
	tt.Frame()

	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{png4}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 5 || app.ComposerDraft() != "[Image #5] " {
		t.Fatalf("Vim Insert Ctrl+V PNG expected 5 attachments and '[Image #5] ' draft, got atts=%d draft=%q",
			len(app.composerAttachments), app.ComposerDraft())
	}

	app.composerDraft = ""
	app.syncComposerFromDraft()
	app.toastText = ""
	app.clipboardPasteReader = nil
	tt.SetClipboard("vim insert plain")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if app.ComposerDraft() != "vim insert plain" {
		t.Fatalf("Vim Insert plain-text Ctrl+V draft = %q, want %q", app.ComposerDraft(), "vim insert plain")
	}
	if app.toastText != "" {
		t.Fatalf("Vim Insert plain-text Ctrl+V must show zero warning toast, got %q", app.toastText)
	}

	// --- D. Vim Normal mode on Timeline / workspace root focus ---
	app.returnToNormalFocus(vim.CtxTimeline)
	tt.Frame()
	app.toastText = ""
	tt.SetClipboard("ignored root text")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 5 || app.toastText != "" {
		t.Fatalf("Vim root plain-text Ctrl+V must not attach or toast; atts=%d toast=%q",
			len(app.composerAttachments), app.toastText)
	}

	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{png5}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 6 {
		t.Fatalf("Vim root Ctrl+V PNG expected 6 attachments, got %d", len(app.composerAttachments))
	}
	if app.vim.Context() != vim.CtxComposer {
		t.Fatalf("Vim root Ctrl+V PNG expected composer context, got %s", app.vim.Context())
	}

	// --- D2. Vim Composer NORMAL mode Ctrl+V and InputCommand("paste") ---
	app.focusComposerNormal()
	tt.Frame()
	pngModal := makeTestPNGWithColor(t, color.RGBA{R: 15, G: 180, B: 130, A: 255})
	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{pngModal}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 7 {
		t.Fatalf("Vim Composer NORMAL Ctrl+V PNG expected 7 attachments, got %d", len(app.composerAttachments))
	}

	pngCmd := makeTestPNGWithColor(t, color.RGBA{R: 210, G: 70, B: 140, A: 255})
	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{pngCmd}}
	}
	if !tt.Command("paste") {
		t.Fatal("expected InputCommand('paste') handled in Vim Composer NORMAL mode for image")
	}
	tt.Frame()
	if len(app.composerAttachments) != 8 {
		t.Fatalf("Vim Composer NORMAL Command('paste') PNG expected 8 attachments, got %d", len(app.composerAttachments))
	}

	// --- D3. Right-click Context Menu on writable Composer (Cut / Copy / Paste / Select All) ---
	app.applyVimMode(false)
	app.composerDraft = ""
	app.syncComposerFromDraft()
	tt.Frame()
	composerRect := app.composerHandle.Bounds()
	if composerRect.W <= 0 || composerRect.H <= 0 {
		t.Fatalf("expected non-zero composer bounds for context menu test, got %+v", composerRect)
	}
	{
		pt := ui.Point{X: composerRect.X + composerRect.W/2, Y: composerRect.Y + composerRect.H/2}
		pngMenu := makeTestPNGWithColor(t, color.RGBA{R: 130, G: 90, B: 245, A: 255})
		app.clipboardPasteReader = func() clipboardPastePayload {
			return clipboardPastePayload{Images: [][]byte{pngMenu}}
		}
		tt.RightClickAt(pt)
		menuItems := tt.Menu()
		hasCut, hasCopy, hasPaste, hasSelectAll := false, false, false, false
		for _, item := range menuItems {
			switch item {
			case "Cut":
				hasCut = true
			case "Copy":
				hasCopy = true
			case "Paste":
				hasPaste = true
			case "Select All":
				hasSelectAll = true
			}
		}
		if !hasCut || !hasCopy || !hasPaste || !hasSelectAll {
			t.Fatalf("expected Cut/Copy/Paste/Select All in composer context menu, got %v", menuItems)
		}
		if err := tt.ChooseMenuItem("Paste"); err != nil {
			t.Fatalf("choose context menu Paste (image): %v", err)
		}
		tt.Frame()
		if len(app.composerAttachments) != 9 || app.ComposerDraft() != "[Image #9] " {
			t.Fatalf("context menu Paste (image) expected 9 attachments and '[Image #9] ' draft, got atts=%d draft=%q",
				len(app.composerAttachments), app.ComposerDraft())
		}

		// Right-click Paste with plain text only -> pastes text normally with zero warning toast.
		app.composerDraft = ""
		app.syncComposerFromDraft()
		app.toastText = ""
		app.clipboardPasteReader = nil
		tt.SetClipboard("menu pasted text")
		tt.RightClickAt(pt)
		if err := tt.ChooseMenuItem("Paste"); err != nil {
			t.Fatalf("choose context menu Paste (text): %v", err)
		}
		tt.Frame()
		if app.ComposerDraft() != "menu pasted text" || app.toastText != "" {
			t.Fatalf("context menu Paste (text) expected 'menu pasted text' and no toast, got draft=%q toast=%q",
				app.ComposerDraft(), app.toastText)
		}
	}

	// --- E. Blocked modal / Settings guard ---
	app.openSettings(settingsPageGeneral)
	tt.Frame()
	png6 := makeTestPNGWithColor(t, color.RGBA{R: 120, G: 120, B: 120, A: 255})
	app.clipboardPasteReader = func() clipboardPastePayload {
		return clipboardPastePayload{Images: [][]byte{png6}}
	}
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if len(app.composerAttachments) != 9 {
		t.Fatalf("Ctrl+V while Settings is open must not attach images to composer; got %d", len(app.composerAttachments))
	}
	app.closeSettings()
	tt.Frame()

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

func TestOfficeConcurrentExternalAttachmentStagingCounter(t *testing.T) {
	wsDir := t.TempDir()
	extDir := t.TempDir()
	extFile1 := filepath.Join(extDir, "q1.xlsx")
	extFile2 := filepath.Join(extDir, "q2.docx")
	if err := os.WriteFile(extFile1, []byte("PK-mock-xlsx-1"), 0o644); err != nil {
		t.Fatalf("write q1.xlsx: %v", err)
	}
	if err := os.WriteFile(extFile2, []byte("PK-mock-docx-2"), 0o644); err != nil {
		t.Fatalf("write q2.docx: %v", err)
	}

	release1 := make(chan struct{})
	release2 := make(chan struct{})
	started := make(chan string, 2)

	srv := &officeMockRPCServer{
		hostID: "host-local",
		project: protocol.Project{
			ID:            "proj-stage",
			HostID:        "host-local",
			Name:          "Stage Project",
			RootPath:      wsDir,
			WorkspaceKind: protocol.WorkspaceKindFolder,
		},
		session: protocol.Session{
			ID:         "sess-stage-1",
			HostID:     "host-local",
			ProjectID:  "proj-stage",
			Title:      "Staging Test",
			Harness:    protocol.HarnessOMP,
			Status:     protocol.SessionIdle,
			AccessMode: protocol.AccessAsk,
		},
		stageHook: func(fileName string) {
			started <- fileName
			switch fileName {
			case "q1.xlsx":
				<-release1
			case "q2.docx":
				<-release2
			}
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
	}, "tok-stage"); err != nil {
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

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return len(app.projects) == 1 && app.activeThread() != nil
	}, "live pool sync")

	// Drop 2 external files concurrently -> attachStagingCount == 2.
	app.handleDroppedLocalFiles([]string{extFile1, extFile2})
	tt.Frame()
	if app.attachStagingCount != 2 || !app.isAttachStagingInFlight() {
		t.Fatalf("expected attachStagingCount=2 while both staging, got %d", app.attachStagingCount)
	}
	if !tt.HasText("Staging attachment…") {
		t.Fatalf("expected staging indicator visible; texts=%v", tt.Texts())
	}

	// Wait for both RPC calls to enter the mock server.
	for i := 0; i < 2; i++ {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for both staging RPCs to start")
		}
	}

	// Finish ONLY the first staging call -> counter must drop to 1 and stay in-flight!
	close(release1)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return len(app.composerAttachments) == 1 && app.attachStagingCount == 1
	}, "first staged attachment completed while second still in flight")
	if !app.isAttachStagingInFlight() || !tt.HasText("Staging attachment…") {
		t.Fatalf("expected staging indicator to remain visible until ALL staged files finish; count=%d texts=%v",
			app.attachStagingCount, tt.Texts())
	}

	// Finish the second staging call -> counter drops to 0 and indicator clears!
	close(release2)
	waitOfficeCond(t, tt, 3*time.Second, func() bool {
		return len(app.composerAttachments) == 2 && app.attachStagingCount == 0
	}, "second staged attachment completed")
	if app.isAttachStagingInFlight() || tt.HasText("Staging attachment…") {
		t.Fatalf("expected staging indicator cleared once all staged files finish; count=%d", app.attachStagingCount)
	}
}

func TestOfficePreviewMDXSVGAndExecutableOpenGuard(t *testing.T) {
	wsDir := t.TempDir()
	svgPath := filepath.Join(wsDir, "logo.svg")
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><rect width="32" height="32" fill="#2563eb"/></svg>`)
	if err := os.WriteFile(svgPath, svgBytes, 0o644); err != nil {
		t.Fatalf("write logo.svg: %v", err)
	}
	mdxPath := filepath.Join(wsDir, "guide.mdx")
	if err := os.WriteFile(mdxPath, []byte("# Guide MDX\n\n## Build & Test\n\nRendered via **Markdown**.\n"), 0o644); err != nil {
		t.Fatalf("write guide.mdx: %v", err)
	}
	ps1Path := filepath.Join(wsDir, "run.ps1")
	if err := os.WriteFile(ps1Path, []byte("Write-Host ok\n"), 0o644); err != nil {
		t.Fatalf("write run.ps1: %v", err)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	if pg := app.activeProject(); pg != nil {
		pg.RootPath = wsDir
		pg.HostID = "host-local"
		pg.HostCapsule = "local"
	}
	if th := app.activeThread(); th != nil {
		th.WorktreePath = wsDir
		th.HostID = "host-local"
		th.HostCapsule = "local"
	}

	// 1. Local artifact scan marks .svg and .mdx as previewable.
	arts := scanLocalWorkspaceArtifacts(wsDir, "", "", 50)
	var sawSVG, sawMDX bool
	for _, a := range arts {
		if a.Name == "logo.svg" && a.Previewable {
			sawSVG = true
		}
		if a.Name == "guide.mdx" && a.Previewable {
			sawMDX = true
		}
	}
	if !sawSVG || !sawMDX {
		t.Fatalf("expected logo.svg and guide.mdx previewable in local artifacts scan; got %+v", arts)
	}

	// 2. Preview Drawer decodes SVG cleanly via decodeMarkdownImageBytes.
	app.openArtifactPreview("logo.svg", protocol.ArtifactCategoryImage)
	if !app.previewOpen || app.previewImage == nil || app.previewErr != "" {
		t.Fatalf("expected SVG preview loaded, got open=%v img=%v err=%q", app.previewOpen, app.previewImage, app.previewErr)
	}

	// 3. Preview Drawer renders .mdx as Markdown (not raw "# Guide MDX") and Outline jump works.
	app.openArtifactPreview("guide.mdx", protocol.ArtifactCategoryDocument)
	tt := ui.NewTester(app.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Guide MDX") || !tt.HasText("Build & Test") || tt.HasText("# Guide MDX") {
		t.Fatalf("expected .mdx rendered as Markdown in Preview Drawer; texts=%v", tt.Texts())
	}
	app.setRightTab(rightTabOutline)
	tt.Frame()
	if !tt.HasText("Build & Test") {
		t.Fatalf("expected Outline tab to show .mdx heading; texts=%v", tt.Texts())
	}
	if err := tt.Click("Build & Test"); err != nil {
		t.Fatalf("click Outline heading: %v", err)
	}

	// 4. Artifacts browser omits Open action for dangerous executable script run.ps1.
	app.closeArtifactPreview()
	app.setRightTab(rightTabArtifacts)
	app.ensureArtifactsLoaded(true)
	tt.Frame()
	if !tt.HasText("run.ps1") {
		t.Fatalf("expected run.ps1 listed in Artifacts browser; texts=%v", tt.Texts())
	}
	// Check Preview toolbar also omits Open in App when previewing run.ps1.
	app.openArtifactPreview("run.ps1", protocol.ArtifactCategoryCode)
	tt.Frame()
	if tt.HasText(app.msgs().PreviewOpenInApp()) {
		t.Fatalf("expected Preview toolbar to omit %q for executable .ps1; texts=%v", app.msgs().PreviewOpenInApp(), tt.Texts())
	}

	assertZeroReactiveHygiene(t, tt, "office-preview-mdx-svg-exec-guard")
}
