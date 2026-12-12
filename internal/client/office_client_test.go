package client_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type officeMockServer struct {
	mu           sync.Mutex
	token        string
	projects     map[string]protocol.Project
	files        map[string][]byte
	deletedMems  []protocol.MemoryDeleteParams
	lastForce    bool
	lastArtifacts protocol.WorkspaceArtifactsParams
	lastPreview  protocol.WorkspacePreviewTableParams
	lastStage    protocol.WorkspaceStageAttachmentParams
	lastBackups  protocol.WorkspaceBackupsParams
	lastRestore  protocol.WorkspaceRestoreBackupParams
	chunkSize    int
	oversizeResp bool

	subsMu      sync.Mutex
	subscribers []transport.Stream
}

func newOfficeMockServer(token string) *officeMockServer {
	return &officeMockServer{
		token:    token,
		projects: make(map[string]protocol.Project),
		files:    make(map[string][]byte),
	}
}

func (m *officeMockServer) broadcastNotification(method string, params any) {
	notif, err := protocol.NewNotification(method, params)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	m.subsMu.Lock()
	subs := append([]transport.Stream(nil), m.subscribers...)
	m.subsMu.Unlock()
	for _, s := range subs {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.WriteFrame(ctx, raw)
		cancel()
	}
}

func (m *officeMockServer) startHTTP(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		stream := transport.NewWSStream(c, protocol.TransportLocal, nil)
		defer stream.Close()
		m.serveStream(r.Context(), stream)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func (m *officeMockServer) serveStream(ctx context.Context, stream transport.Stream) {
	defer func() {
		m.subsMu.Lock()
		for i, s := range m.subscribers {
			if s == stream {
				m.subscribers = append(m.subscribers[:i], m.subscribers[i+1:]...)
				break
			}
		}
		m.subsMu.Unlock()
	}()

	for {
		raw, err := stream.ReadFrame(ctx)
		if err != nil {
			return
		}
		var req protocol.Request
		if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil || req.ID.IsZero() {
			continue
		}
		res, rpcErr := m.dispatch(stream, req.Method, req.Params)
		var resp *protocol.Response
		if rpcErr != nil {
			resp = protocol.NewErrorResponse(*req.ID, rpcErr)
		} else {
			resp, _ = protocol.NewResponse(*req.ID, res)
		}
		out, _ := json.Marshal(resp)
		if err := stream.WriteFrame(ctx, out); err != nil {
			return
		}
	}
}

func (m *officeMockServer) dispatch(stream transport.Stream, method string, params json.RawMessage) (any, *protocol.RPCError) {
	switch method {
	case protocol.MethodAuthHandshake:
		return protocol.AuthHandshakeResponse{
			HostID:        "local",
			HostName:      "office-host",
			DaemonVersion: "0.2.0",
			SchemaVersion: protocol.SchemaVersion,
			CurrentSeq:    0,
			ZeroTelemetry: true,
		}, nil
	case protocol.MethodEventsReplay:
		return protocol.ReplayEventsResult{CurrentSeq: 0}, nil
	case protocol.MethodEventsSubscribe:
		m.subsMu.Lock()
		m.subscribers = append(m.subscribers, stream)
		m.subsMu.Unlock()
		return map[string]any{"ok": true}, nil
	case protocol.MethodProjectList:
		m.mu.Lock()
		list := make([]protocol.Project, 0, len(m.projects))
		for _, p := range m.projects {
			list = append(list, p)
		}
		m.mu.Unlock()
		return map[string]any{"projects": list}, nil
	case protocol.MethodProjectSetProfile:
		var p protocol.ProjectSetProfileParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, err.Error(), nil)
		}
		m.mu.Lock()
		proj, ok := m.projects[p.ProjectID]
		if !ok {
			m.mu.Unlock()
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "project not found", nil)
		}
		proj.WorkspaceProfile = p.WorkspaceProfile
		proj.UpdatedAt = time.Now().UTC()
		m.projects[p.ProjectID] = proj
		m.mu.Unlock()
		return map[string]any{"project": proj}, nil
	case protocol.MethodWorkspaceArtifacts:
		var p protocol.WorkspaceArtifactsParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastArtifacts = p
		m.mu.Unlock()
		return protocol.WorkspaceArtifactsResult{
			ProjectID:  p.ProjectID,
			WorktreeID: p.WorktreeID,
			RootPath:   "/workspace/q4-report",
			Artifacts: []protocol.ArtifactInfo{
				{
					Path:           "budget/q4_summary.xlsx",
					Name:           "q4_summary.xlsx",
					Category:       protocol.ArtifactCategorySpreadsheet,
					MimeType:       protocol.DetectMimeTypeByPath("q4_summary.xlsx"),
					SizeBytes:      48210,
					Binary:         true,
					ModifiedAt:     time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC),
					Status:         "M",
					HasBackup:      true,
					LatestBackupID: "bkp-1",
					Previewable:    true,
				},
			},
			Truncated: false,
		}, nil
	case protocol.MethodWorkspaceReadFile:
		var p protocol.WorkspaceReadFileParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		data, exists := m.files[p.Path]
		forcedChunk := m.chunkSize
		oversize := m.oversizeResp
		m.mu.Unlock()
		if !exists {
			return nil, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "file not found", nil)
		}
		sum := sha256.Sum256(data)
		total := int64(len(data))
		start := p.Offset
		if start < 0 {
			start = 0
		}
		if start > total {
			start = total
		}
		limit := int64(p.MaxBytes)
		if limit <= 0 {
			limit = total - start
		}
		if forcedChunk > 0 && int64(forcedChunk) < limit {
			limit = int64(forcedChunk)
		}
		end := start + limit
		if oversize {
			end = total
		}
		if end > total {
			end = total
		}
		slice := data[start:end]
		return protocol.WorkspaceReadFileResult{
			Path:       p.Path,
			Name:       p.Path,
			MimeType:   protocol.DetectMimeTypeByPath(p.Path),
			SizeBytes:  total,
			Offset:     start,
			BytesRead:  len(slice),
			DataBase64: base64.StdEncoding.EncodeToString(slice),
			EOF:        end >= total,
			SHA256:     hex.EncodeToString(sum[:]),
		}, nil
	case protocol.MethodWorkspacePreviewTable:
		var p protocol.WorkspacePreviewTableParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastPreview = p
		m.mu.Unlock()
		sheet := p.Sheet
		if sheet == "" {
			sheet = "Summary"
		}
		return protocol.WorkspaceTablePreview{
			Path:        p.Path,
			Format:      "xlsx",
			Sheets:      []string{"Summary", "Details"},
			ActiveSheet: sheet,
			TotalRows:   2,
			TotalCols:   2,
			OffsetRow:   p.OffsetRow,
			Headers:     []string{"Region", "Revenue"},
			Rows:        [][]string{{"APAC", "125000"}, {"EMEA", "98000"}},
		}, nil
	case protocol.MethodWorkspaceStageAttachment:
		var p protocol.WorkspaceStageAttachmentParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastStage = p
		m.mu.Unlock()
		raw, _ := base64.StdEncoding.DecodeString(p.DataBase64)
		return protocol.WorkspaceStageAttachmentResult{
			Path:         "/workspace/q4-report/.skein/inbox/" + p.FileName,
			RelativePath: ".skein/inbox/" + p.FileName,
			SizeBytes:    int64(len(raw)),
			MimeType:     p.MimeType,
			Category:     protocol.ClassifyArtifactCategory(p.FileName),
			Summary:      "Staged spreadsheet (2 rows)",
		}, nil
	case protocol.MethodWorkspaceBackups:
		var p protocol.WorkspaceBackupsParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastBackups = p
		m.mu.Unlock()
		return protocol.WorkspaceBackupsResult{
			Backups: []protocol.WorkspaceBackupEntry{
				{
					ID:           "bkp-1",
					OriginalPath: "budget/q4_summary.xlsx",
					BackupPath:   ".skein/backups/bkp-1_q4_summary.xlsx",
					SizeBytes:    47100,
					CreatedAt:    time.Date(2026, 12, 12, 9, 30, 0, 0, time.UTC),
					Reason:       "pre-agent-edit",
				},
			},
		}, nil
	case protocol.MethodWorkspaceRestoreBackup:
		var p protocol.WorkspaceRestoreBackupParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastRestore = p
		m.mu.Unlock()
		return protocol.WorkspaceRestoreBackupResult{
			RestoredPath: "budget/q4_summary.xlsx",
			BackupID:     p.BackupID,
		}, nil
	case protocol.MethodMemoryDelete:
		var p protocol.MemoryDeleteParams
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.deletedMems = append(m.deletedMems, p)
		m.mu.Unlock()
		return map[string]any{"deleted": true}, nil
	case protocol.MethodDaemonOfficeToolchain:
		var p struct {
			Force bool `json:"force"`
		}
		_ = json.Unmarshal(params, &p)
		m.mu.Lock()
		m.lastForce = p.Force
		m.mu.Unlock()
		return protocol.OfficeToolchainReport{
			CheckedAt:       time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC),
			PythonAvailable: true,
			PythonBinary:    "/usr/bin/python3",
			PythonVersion:   "3.12.4",
			Tools: []protocol.OfficeToolStatus{
				{Name: "openpyxl", Kind: "python_pkg", Available: true, Version: "3.1.5"},
				{Name: "pandoc", Kind: "cli", Available: false, InstallHint: "winget install JohnMacFarlane.Pandoc"},
			},
		}, nil
	default:
		return nil, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, method, nil)
	}
}

func TestPoolOfficeRPCsAndProjection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	const (
		hostID = "host-office-test"
		token  = "office-token"
	)

	mock := newOfficeMockServer(token)
	mock.projects["proj-folder"] = protocol.Project{
		ID:               "proj-folder",
		HostID:           "local",
		Name:             "Q4 Finance",
		RootPath:         "/workspace/q4-report",
		WorkspaceKind:    protocol.WorkspaceKindFolder,
		WorkspaceProfile: protocol.WorkspaceProfileAuto,
	}
	payloadBytes := bytes.Repeat([]byte("ABCDEF0123"), 25) // 250 bytes
	mock.files["charts/revenue.png"] = payloadBytes
	mock.files["empty.txt"] = []byte{}
	mock.chunkSize = 64

	wsURL := mock.startHTTP(t)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "office-host",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	projects, err := pool.ListProjects(ctx, hostID)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != 1 || projects[0].WorkspaceKind != protocol.WorkspaceKindFolder || projects[0].WorkspaceProfile != protocol.WorkspaceProfileAuto {
		t.Fatalf("unexpected projects after ListProjects: %+v", projects)
	}

	// 1. SetProjectProfile validates invalid values and updates projected snapshot on success.
	if _, err := pool.SetProjectProfile(ctx, hostID, "proj-folder", protocol.WorkspaceProfile("bogus")); err == nil {
		t.Fatalf("expected invalid workspace_profile error")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams, got %T (%v)", err, err)
		}
	}

	subCh := make(chan struct{}, 8)
	unsub := pool.Subscribe(func() {
		select {
		case subCh <- struct{}{}:
		default:
		}
	})
	defer unsub()

	updatedProj, err := pool.SetProjectProfile(ctx, hostID, "proj-folder", protocol.WorkspaceProfileOffice)
	if err != nil {
		t.Fatalf("SetProjectProfile: %v", err)
	}
	if updatedProj.WorkspaceProfile != protocol.WorkspaceProfileOffice || updatedProj.HostID != hostID {
		t.Fatalf("unexpected updated project: %+v", updatedProj)
	}
	snap := pool.Snapshot()
	if len(snap.Projects) != 1 || snap.Projects[0].WorkspaceProfile != protocol.WorkspaceProfileOffice || snap.Projects[0].WorkspaceKind != protocol.WorkspaceKindFolder {
		t.Fatalf("SetProjectProfile did not update snapshot: %+v", snap.Projects)
	}

	// 2. NotifyProjectUpdated preserves WorkspaceKind/WorkspaceProfile on partial update and updates when explicit.
	mock.broadcastNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: protocol.Project{
			ID:            "proj-folder",
			HostID:        "local",
			Name:          "Q4 Finance",
			RootPath:      "/workspace/q4-report",
			IconHash:      "icon-h1",
			IconPNGBase64: "AQID",
		},
	})
	deadline := time.After(3 * time.Second)
	for {
		s := pool.Snapshot()
		if len(s.Projects) == 1 && s.Projects[0].IconHash == "icon-h1" {
			if s.Projects[0].WorkspaceKind != protocol.WorkspaceKindFolder || s.Projects[0].WorkspaceProfile != protocol.WorkspaceProfileOffice {
				t.Fatalf("partial NotifyProjectUpdated clobbered workspace metadata: %+v", s.Projects[0])
			}
			break
		}
		select {
		case <-subCh:
		case <-deadline:
			t.Fatalf("timed out waiting for partial NotifyProjectUpdated")
		}
	}

	mock.broadcastNotification(protocol.NotifyProjectUpdated, protocol.ProjectUpdatedPayload{
		Project: protocol.Project{
			ID:               "proj-folder",
			HostID:           "local",
			Name:             "Q4 Finance",
			RootPath:         "/workspace/q4-report",
			WorkspaceKind:    protocol.WorkspaceKindFolder,
			WorkspaceProfile: protocol.WorkspaceProfileCode,
		},
	})
	deadline = time.After(3 * time.Second)
	for {
		s := pool.Snapshot()
		if len(s.Projects) == 1 && s.Projects[0].WorkspaceProfile == protocol.WorkspaceProfileCode {
			break
		}
		select {
		case <-subCh:
		case <-deadline:
			t.Fatalf("timed out waiting for explicit WorkspaceProfile NotifyProjectUpdated")
		}
	}

	// 3. DiffUpdated preserves binary/artifact DiffFileStat fields and deep-copies ModifiedAt.
	modTime := time.Date(2026, 12, 12, 15, 30, 0, 0, time.UTC)
	diffEnv, err := protocol.NewEventEnvelope(1, 1, "sess-office", "", modTime, protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID: "wt-folder",
		Files: []protocol.DiffFileStat{
			{
				Path:       "budget/q4_summary.xlsx",
				Status:     "M",
				Binary:     true,
				SizeBytes:  48210,
				MimeType:   protocol.DetectMimeTypeByPath("q4_summary.xlsx"),
				ModifiedAt: &modTime,
				Category:   protocol.ArtifactCategorySpreadsheet,
				BackupID:   "bkp-1",
			},
		},
	})
	if err != nil {
		t.Fatalf("NewEventEnvelope: %v", err)
	}
	mock.broadcastNotification(protocol.NotifyEvent, *diffEnv)
	deadline = time.After(3 * time.Second)
	for {
		s := pool.Snapshot()
		if d, ok := s.Diffs["sess-office"]; ok && len(d.Files) == 1 {
			st := d.Files[0]
			if !st.Binary || st.SizeBytes != 48210 || st.Category != protocol.ArtifactCategorySpreadsheet || st.BackupID != "bkp-1" || st.ModifiedAt == nil || !st.ModifiedAt.Equal(modTime) {
				t.Fatalf("DiffFileStat metadata not preserved: %+v", st)
			}
			// Mutate snapshot's ModifiedAt pointer and confirm subsequent snapshot is unaffected.
			*st.ModifiedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
			s2 := pool.Snapshot()
			if !s2.Diffs["sess-office"].Files[0].ModifiedAt.Equal(modTime) {
				t.Fatalf("ModifiedAt pointer was aliased across snapshots")
			}
			break
		}
		select {
		case <-subCh:
		case <-deadline:
			t.Fatalf("timed out waiting for EventDiffUpdated")
		}
	}

	// 4. ListWorkspaceArtifacts
	artRes, err := pool.ListWorkspaceArtifacts(ctx, hostID, protocol.WorkspaceArtifactsParams{
		ProjectID: "proj-folder",
		Category:  protocol.ArtifactCategorySpreadsheet,
		Limit:     50,
	})
	if err != nil {
		t.Fatalf("ListWorkspaceArtifacts: %v", err)
	}
	if len(artRes.Artifacts) != 1 || artRes.Artifacts[0].LatestBackupID != "bkp-1" || !artRes.Artifacts[0].Previewable {
		t.Fatalf("unexpected artifacts result: %+v", artRes)
	}

	// 5. ReadWorkspaceFileChunk + ReadWorkspaceFileAll (multi-chunk, empty, and cap enforcement)
	chunk, err := pool.ReadWorkspaceFileChunk(ctx, hostID, protocol.WorkspaceReadFileParams{
		ProjectID: "proj-folder",
		Path:      "charts/revenue.png",
		Offset:    0,
		MaxBytes:  64,
	})
	if err != nil {
		t.Fatalf("ReadWorkspaceFileChunk: %v", err)
	}
	if chunk.BytesRead != 64 || chunk.EOF || chunk.SizeBytes != 250 {
		t.Fatalf("unexpected first chunk: %+v", chunk)
	}

	allBytes, meta, err := pool.ReadWorkspaceFileAll(ctx, hostID, "proj-folder", "", "charts/revenue.png", 1024)
	if err != nil {
		t.Fatalf("ReadWorkspaceFileAll: %v", err)
	}
	if !bytes.Equal(allBytes, payloadBytes) || !meta.EOF || meta.BytesRead != len(payloadBytes) || meta.SHA256 == "" {
		t.Fatalf("unexpected ReadWorkspaceFileAll result: len=%d meta=%+v", len(allBytes), meta)
	}

	emptyBytes, emptyMeta, err := pool.ReadWorkspaceFileAll(ctx, hostID, "proj-folder", "", "empty.txt", 1024)
	if err != nil {
		t.Fatalf("ReadWorkspaceFileAll(empty): %v", err)
	}
	if len(emptyBytes) != 0 || !emptyMeta.EOF {
		t.Fatalf("unexpected empty file result: len=%d meta=%+v", len(emptyBytes), emptyMeta)
	}

	cappedBytes, cappedMeta, err := pool.ReadWorkspaceFileAll(ctx, hostID, "proj-folder", "", "charts/revenue.png", 100)
	if err != nil {
		t.Fatalf("ReadWorkspaceFileAll(capped): %v", err)
	}
	if len(cappedBytes) != 100 || !bytes.Equal(cappedBytes, payloadBytes[:100]) || cappedMeta.EOF {
		t.Fatalf("expected capped 100 bytes with EOF=false, got len=%d meta=%+v", len(cappedBytes), cappedMeta)
	}

	// Oversized server chunk must still respect maxTotalBytes cap.
	mock.mu.Lock()
	mock.oversizeResp = true
	mock.mu.Unlock()
	clippedBytes, clippedMeta, err := pool.ReadWorkspaceFileAll(ctx, hostID, "proj-folder", "", "charts/revenue.png", 80)
	if err != nil {
		t.Fatalf("ReadWorkspaceFileAll(oversize): %v", err)
	}
	if len(clippedBytes) != 80 || clippedMeta.EOF {
		t.Fatalf("expected clipped 80 bytes with EOF=false, got len=%d meta=%+v", len(clippedBytes), clippedMeta)
	}

	// 6. PreviewWorkspaceTable
	tblPrev, err := pool.PreviewWorkspaceTable(ctx, hostID, protocol.WorkspacePreviewTableParams{
		ProjectID: "proj-folder",
		Path:      "budget/q4_summary.xlsx",
		Sheet:     "Details",
		MaxRows:   50,
		MaxCols:   10,
	})
	if err != nil {
		t.Fatalf("PreviewWorkspaceTable: %v", err)
	}
	if tblPrev.ActiveSheet != "Details" || len(tblPrev.Sheets) != 2 || len(tblPrev.Rows) != 2 {
		t.Fatalf("unexpected table preview: %+v", tblPrev)
	}

	// 7. StageWorkspaceAttachment
	stageRes, err := pool.StageWorkspaceAttachment(ctx, hostID, protocol.WorkspaceStageAttachmentParams{
		ProjectID:  "proj-folder",
		FileName:   "intake.xlsx",
		MimeType:   protocol.DetectMimeTypeByPath("intake.xlsx"),
		DataBase64: base64.StdEncoding.EncodeToString([]byte("xlsx-bytes")),
	})
	if err != nil {
		t.Fatalf("StageWorkspaceAttachment: %v", err)
	}
	if stageRes.Category != protocol.ArtifactCategorySpreadsheet || stageRes.SizeBytes != 10 {
		t.Fatalf("unexpected stage result: %+v", stageRes)
	}

	// 8. ListWorkspaceBackups & RestoreWorkspaceBackup
	bkpList, err := pool.ListWorkspaceBackups(ctx, hostID, protocol.WorkspaceBackupsParams{
		ProjectID: "proj-folder",
		Path:      "budget/q4_summary.xlsx",
	})
	if err != nil {
		t.Fatalf("ListWorkspaceBackups: %v", err)
	}
	if len(bkpList.Backups) != 1 || bkpList.Backups[0].ID != "bkp-1" {
		t.Fatalf("unexpected backups list: %+v", bkpList)
	}

	restoreRes, err := pool.RestoreWorkspaceBackup(ctx, hostID, protocol.WorkspaceRestoreBackupParams{
		ProjectID: "proj-folder",
		BackupID:  "bkp-1",
	})
	if err != nil {
		t.Fatalf("RestoreWorkspaceBackup: %v", err)
	}
	if restoreRes.BackupID != "bkp-1" || restoreRes.RestoredPath != "budget/q4_summary.xlsx" {
		t.Fatalf("unexpected restore result: %+v", restoreRes)
	}

	// 9. DeleteMemory
	if err := pool.DeleteMemory(ctx, hostID, protocol.MemoryDeleteParams{
		ProjectID: "proj-folder",
		Scope:     "project",
		Key:       "currency",
	}); err != nil {
		t.Fatalf("DeleteMemory: %v", err)
	}
	mock.mu.Lock()
	gotDeleted := append([]protocol.MemoryDeleteParams(nil), mock.deletedMems...)
	mock.mu.Unlock()
	if len(gotDeleted) != 1 || gotDeleted[0].Key != "currency" || gotDeleted[0].Scope != "project" {
		t.Fatalf("unexpected deleted memories: %+v", gotDeleted)
	}

	// 10. ProbeOfficeToolchain
	tcReport, err := pool.ProbeOfficeToolchain(ctx, hostID, true)
	if err != nil {
		t.Fatalf("ProbeOfficeToolchain: %v", err)
	}
	if !tcReport.PythonAvailable || tcReport.PythonVersion != "3.12.4" || len(tcReport.Tools) != 2 {
		t.Fatalf("unexpected toolchain report: %+v", tcReport)
	}
	mock.mu.Lock()
	gotForce := mock.lastForce
	mock.mu.Unlock()
	if !gotForce {
		t.Fatalf("expected force=true forwarded to daemon.office_toolchain")
	}
}

func TestOfficeLayer1PresenterHelpers(t *testing.T) {
	files := []protocol.DiffFileStat{
		{Path: "~$budget.xlsx", Status: "M", Binary: true},
		{Path: "scripts/build.py", Status: "M", Additions: 20},
		{Path: "reports/q4_summary.xlsx", Status: "M", Binary: true, SizeBytes: 4096},
	}

	ordered := client.OrderDiffFilesForProfile(files, protocol.DiffOrderSmart, protocol.WorkspaceProfileOffice)
	if len(ordered) != 3 {
		t.Fatalf("expected 3 ordered files, got %d", len(ordered))
	}
	if ordered[0].Stat.Path != "reports/q4_summary.xlsx" || ordered[0].Importance != protocol.DiffImportanceCore {
		t.Fatalf("expected office spreadsheet first as core, got %+v", ordered[0])
	}
	if ordered[1].Stat.Path != "scripts/build.py" || ordered[1].Importance != protocol.DiffImportanceSupporting {
		t.Fatalf("expected python script second as supporting, got %+v", ordered[1])
	}
	if ordered[2].Stat.Path != "~$budget.xlsx" || ordered[2].Importance != protocol.DiffImportanceMuted {
		t.Fatalf("expected office lockfile last as muted, got %+v", ordered[2])
	}

	md := "# 季度汇报\n\n## 收入概览\n\n| 地区 | 收入 |\n| :--- | ---: |\n| 华东 | **120万** |\n| 华南 | 85万 |\n"
	tables := client.ExtractMarkdownTables(md)
	if len(tables) != 1 || len(tables[0].Headers) != 2 || len(tables[0].Rows) != 2 {
		t.Fatalf("unexpected extracted tables: %+v", tables)
	}

	tsv := client.FormatMarkdownTableTSV(tables[0])
	if !strings.Contains(tsv, "地区\t收入\n华东\t120万\n华南\t85万") {
		t.Fatalf("unexpected TSV: %q", tsv)
	}

	csvWithBOM := client.FormatMarkdownTableCSV(tables[0], true)
	if !strings.HasPrefix(csvWithBOM, "\xEF\xBB\xBF") || !strings.Contains(csvWithBOM, "华东,120万") {
		t.Fatalf("unexpected CSV with BOM: %q", csvWithBOM)
	}

	plain := client.StripMarkdownToPlainText(md)
	if strings.Contains(plain, "**") || strings.Contains(plain, "# ") || !strings.Contains(plain, "季度汇报") {
		t.Fatalf("unexpected plain text: %q", plain)
	}

	outline := client.ExtractMarkdownOutline(md)
	if len(outline) != 2 || outline[0].Level != 1 || outline[0].Title != "季度汇报" || outline[1].Level != 2 {
		t.Fatalf("unexpected outline: %+v", outline)
	}
}
