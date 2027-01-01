package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type perfPipeStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	wMu sync.Mutex
}

func (s *perfPipeStream) ReadFrame(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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

func (s *perfPipeStream) WriteFrame(ctx context.Context, payload []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.wMu.Lock()
	defer s.wMu.Unlock()
	n := len(payload)
	hdr := [4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)}
	if _, err := s.w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := s.w.Write(payload)
	return err
}

func (s *perfPipeStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *perfPipeStream) Close() error {
	_ = s.w.Close()
	return s.r.Close()
}

type perfPoolMockServer struct {
	hostID          string
	project         protocol.Project
	worktree        protocol.WorktreeInfo
	sessions        []protocol.Session
	eventsBySession map[string][]protocol.EventEnvelope
	worktreeFiles   []string
	diffFiles       []protocol.DiffFileStat
	maxSeq          uint64
}

func newPerfPoolMockServer(tb testing.TB, numSessions, toolsPerSession, numWorktreeFiles int) *perfPoolMockServer {
	tb.Helper()
	t0 := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	hostID := "host-perf"
	proj := protocol.Project{
		ID:            "proj-perf",
		HostID:        hostID,
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     t0.Add(-time.Hour),
		UpdatedAt:     t0,
	}
	wt := protocol.WorktreeInfo{
		ID:         "wt-perf-main",
		ProjectID:  proj.ID,
		Name:       "main",
		Path:       "/repo/skein",
		Branch:     "main",
		BaseBranch: "main",
		IsMain:     true,
	}

	knownFiles := []string{
		"internal/client/pool.go",
		"apps/desktop/internal/gui/timeline.go",
		"apps/desktop/internal/gui/app.go",
		"apps/other/app.go",
		"Makefile",
		"README.md",
		"PLAN.md",
	}
	files := make([]string, 0, max(numWorktreeFiles, len(knownFiles)))
	files = append(files, knownFiles...)
	for i := 0; len(files) < numWorktreeFiles; i++ {
		files = append(files, fmt.Sprintf("internal/pkg%02d/file_%04d.go", i%20, i))
	}

	caps := protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}

	var seq uint64
	sessions := make([]protocol.Session, 0, numSessions)
	eventsBySession := make(map[string][]protocol.EventEnvelope, numSessions)

	for s := 0; s < numSessions; s++ {
		sid := fmt.Sprintf("sess-perf-%02d", s)
		turnID := fmt.Sprintf("turn-perf-%02d", s)
		var sseq uint64
		var evs []protocol.EventEnvelope
		addEv := func(typ protocol.EventType, payload any) {
			seq++
			sseq++
			env, err := protocol.NewEventEnvelope(seq, sseq, sid, turnID, t0.Add(time.Duration(seq)*time.Millisecond), typ, payload)
			if err != nil {
				tb.Fatalf("NewEventEnvelope(%s): %v", typ, err)
			}
			evs = append(evs, *env)
		}

		addEv(protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  turnID,
			Harness: protocol.HarnessCodex,
			Prompt:  fmt.Sprintf("Inspect performance bottlenecks in session %02d", s),
		})
		for tc := 0; tc < toolsPerSession; tc++ {
			tcID := fmt.Sprintf("tc-%02d-%03d", s, tc)
			kind := "read"
			name := "read_file"
			input := fmt.Sprintf(`{"path":"internal/pkg%02d/file_%04d.go"}`, tc%20, tc)
			if tc%4 == 0 {
				kind = "command"
				name = "run_command"
				input = fmt.Sprintf(`{"command":"go test ./internal/pkg%02d"}`, tc%20)
			} else if tc%4 == 1 {
				kind = "edit"
				name = "edit_file"
				input = fmt.Sprintf(`{"path":"internal/pkg%02d/file_%04d.go"}`, tc%20, tc)
			}
			addEv(protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: tcID,
				Name:       name,
				Kind:       kind,
				Input:      json.RawMessage(input),
				Locations:  []protocol.FileLocation{{Path: fmt.Sprintf("internal/pkg%02d/file_%04d.go", tc%20, tc), StartLine: 10}},
				Status:     "running",
			})
			addEv(protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
				ToolCallID:  tcID,
				Status:      "done",
				OutputDelta: fmt.Sprintf("ok %s", tcID),
				Additions:   2,
				Deletions:   1,
			})
		}
		addEv(protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: fmt.Sprintf("msg-perf-%02d", s),
			Role:      protocol.RoleAssistant,
			Content:   fmt.Sprintf("Reviewed `internal/client/pool.go` and `pool.go:42` in session %02d (ignored `nil`, `true`, `ctx`, `x = 1`).", s),
		})
		addEv(protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     turnID,
			StopReason: "end_turn",
			DurationMs: 1400,
		})

		eventsBySession[sid] = evs
		sessions = append(sessions, protocol.Session{
			ID:           sid,
			ProjectID:    proj.ID,
			WorktreeID:   wt.ID,
			HostID:       hostID,
			Title:        fmt.Sprintf("Perf Session %02d", s),
			Harness:      protocol.HarnessCodex,
			Model:        "gpt-5.3-codex",
			AccessMode:   protocol.AccessAsk,
			Status:       protocol.SessionIdle,
			Capabilities: caps,
			LastSeq:      seq,
			CreatedAt:    t0.Add(time.Duration(s) * time.Minute),
			UpdatedAt:    t0.Add(time.Duration(numSessions-s) * time.Minute),
		})
	}

	return &perfPoolMockServer{
		hostID:          hostID,
		project:         proj,
		worktree:        wt,
		sessions:        sessions,
		eventsBySession: eventsBySession,
		worktreeFiles:   files,
		diffFiles: []protocol.DiffFileStat{
			{Path: "internal/transport/ssh.go", Status: "M", Additions: 24, Deletions: 5},
			{Path: "internal/client/projection.go", Status: "M", Additions: 80, Deletions: 12},
		},
		maxSeq: seq,
	}
}

func (m *perfPoolMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *perfPoolMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &perfPipeStream{r: s2cR, w: c2sW}
	srv := &perfPipeStream{r: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *perfPoolMockServer) serve(s *perfPipeStream) {
	defer s.Close()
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
				HostID:        m.hostID,
				HostName:      "perfbox",
				DaemonVersion: "0.2.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    m.maxSeq,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsSubscribe:
			sendOK(reqID, map[string]any{"subscribed": true})
		case protocol.MethodEventsReplay:
			var p protocol.ReplayEventsParams
			_ = json.Unmarshal(req.Params, &p)
			if p.SessionID == "" {
				sendOK(reqID, protocol.ReplayEventsResult{Events: nil, CurrentSeq: m.maxSeq, HasMore: false})
				continue
			}
			all := m.eventsBySession[p.SessionID]
			limit := p.Limit
			if limit <= 0 {
				limit = 500
			}
			var page []protocol.EventEnvelope
			hasMore := false
			for _, ev := range all {
				if ev.Seq <= p.AfterSeq {
					continue
				}
				if len(page) >= limit {
					hasMore = true
					break
				}
				page = append(page, ev)
			}
			sendOK(reqID, protocol.ReplayEventsResult{
				Events:     page,
				CurrentSeq: m.maxSeq,
				HasMore:    hasMore,
			})
		case protocol.MethodProjectList:
			sendOK(reqID, []protocol.Project{m.project})
		case protocol.MethodWorktreeList:
			sendOK(reqID, []protocol.WorktreeInfo{m.worktree})
		case protocol.MethodSessionList:
			sendOK(reqID, m.sessions)
		case protocol.MethodApprovalList:
			sendOK(reqID, []protocol.ApprovalRequest{})
		case protocol.MethodWorktreeDiff:
			sendOK(reqID, protocol.DiffUpdatedPayload{
				WorktreeID:     m.worktree.ID,
				Files:          m.diffFiles,
				TotalAdditions: 104,
				TotalDeletions: 17,
			})
		case protocol.MethodWorktreeFiles:
			var p protocol.ListWorktreeFilesParams
			_ = json.Unmarshal(req.Params, &p)
			sendOK(reqID, protocol.ListWorktreeFilesResult{
				WorktreeID: p.WorktreeID,
				Files:      m.worktreeFiles,
			})
		default:
			sendOK(reqID, map[string]any{"ok": true})
		}
	}
}

func seedHeavyLongSessionDesktopApp(tb testing.TB) (*App, *client.Pool, func()) {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	srv := newPerfPoolMockServer(tb, 10, 100, 1500)
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	if err := pool.AddHost(protocol.HostInfo{
		ID:            srv.hostID,
		Name:          "perfbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://perfbox",
		ZeroTelemetry: true,
	}, "tok-perf"); err != nil {
		tb.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		tb.Fatalf("ConnectHost: %v", err)
	}
	if err := pool.HydrateHostWorkspace(ctx, srv.hostID); err != nil {
		tb.Fatalf("HydrateHostWorkspace: %v", err)
	}
	if _, err := pool.ListWorktreeFiles(ctx, srv.hostID, protocol.ListWorktreeFilesParams{
		ProjectID:  srv.project.ID,
		WorktreeID: srv.worktree.ID,
		Limit:      1500,
	}); err != nil {
		tb.Fatalf("ListWorktreeFiles: %v", err)
	}

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	app.syncFromPool()

	cleanup := func() {
		app.Close()
		_ = pool.Close()
	}
	return app, pool, cleanup
}

func TestDesktopResolveMarkdownCodeLinkAccuracyAndCache(t *testing.T) {
	app, pool, cleanup := seedHeavyLongSessionDesktopApp(t)
	defer cleanup()

	// Verify fixture scale: 10 sessions, 100 tool calls per session, 1,500 worktree files.
	if got := len(app.flatThreads); got != 10 {
		t.Fatalf("expected 10 synced sessions, got %d", got)
	}
	wtFiles := pool.WorktreeFilesForKeys("wt-perf-main")
	if len(wtFiles) != 1500 {
		t.Fatalf("expected 1500 worktree files in pool, got %d", len(wtFiles))
	}
	if sum := pool.SessionActivitySummary("sess-perf-00"); sum.TotalCount != 100 {
		t.Fatalf("expected 100 tool calls on sess-perf-00, got %d", sum.TotalCount)
	}

	// Verify mdOpts vs mdPlainOpts wiring.
	if app.mdOpts.Block == nil {
		t.Fatal("expected app.mdOpts.Block configured for GFM table blocks")
	}
	if app.mdPlainOpts.Block != nil {
		t.Fatal("expected app.mdPlainOpts.Block == nil for table-free messages/chunks")
	}
	if app.mdPlainOpts.Theme == nil || app.mdPlainOpts.Theme != app.mdOpts.Theme {
		t.Fatal("expected app.mdPlainOpts.Theme synced to app.mdOpts.Theme")
	}
	if app.mdPlainOpts.CodeLink == nil || app.mdPlainOpts.OnLink == nil {
		t.Fatal("expected app.mdPlainOpts link hooks wired")
	}

	// 1. Pre-filter rejects non-path inline code BEFORE building mdLinkIdx or touching pool.
	app.mdLinkIdx = nil
	rejects := []string{
		"",
		"   ",
		"nil",
		"true",
		"false",
		"ctx",
		"x = 1",
		"colors.accent",
		"v1.2.3",
		"app.pool",
		"/review",
		"-flag",
		"@user",
		"$HOME",
		"#heading",
		"https://example.com/internal/client/pool.go",
		"go test ./...",
		"line1\ninternal/client/pool.go",
		strings.Repeat("a", markdownCodeLinkMaxBytes+10) + ".go",
	}
	for _, tok := range rejects {
		if dest, ok := app.resolveMarkdownCodeLink(tok); ok {
			t.Errorf("expected non-path token %q rejected, got %q", tok, dest)
		}
	}
	if app.mdLinkIdx != nil {
		t.Fatal("expected syntactic pre-filter to reject non-path tokens without building mdLinkIdx")
	}

	// 2. Real workspace, diff, bare filename, and suffix-disambiguated paths resolve with 100% accuracy.
	positives := []struct {
		code string
		want string
	}{
		{"internal/client/pool.go", "internal/client/pool.go"},
		{"pool.go:42", "internal/client/pool.go#L42"},
		{"timeline.go:10-20", "apps/desktop/internal/gui/timeline.go#L10-L20"},
		{"Makefile", "Makefile"},
		{"README.md", "README.md"},
		{"PLAN.md#L12", "PLAN.md#L12"},
		{"internal/pkg05/file_0125.go#L88", "internal/pkg05/file_0125.go#L88"},
		{"gui/app.go:12", "apps/desktop/internal/gui/app.go#L12"},
		{"ssh.go:9", "internal/transport/ssh.go#L9"},
	}
	for _, tc := range positives {
		got, ok := app.resolveMarkdownCodeLink(tc.code)
		if !ok || got != tc.want {
			t.Errorf("resolveMarkdownCodeLink(%q) = (%q, %v), want (%q, true)", tc.code, got, ok, tc.want)
		}
	}

	// Ambiguous bare filename "app.go" without line ref must NOT falsely match either apps/desktop/.../app.go or apps/other/app.go.
	if got, ok := app.resolveMarkdownCodeLink("app.go"); ok {
		t.Errorf("expected ambiguous bare filename app.go rejected, got %q", got)
	}

	// 3. Repeated calls reuse the exact same mdLinkIdx pointer and serve from codeCache.
	idx1 := app.mdLinkIdx
	if idx1 == nil {
		t.Fatal("expected mdLinkIdx populated after positive resolutions")
	}
	if len(idx1.worktreePaths) != 1500 {
		t.Fatalf("expected 1500 indexed worktree paths, got %d", len(idx1.worktreePaths))
	}
	if len(idx1.codeCache) < len(positives) {
		t.Fatalf("expected codeCache populated (>= %d), got %d", len(positives), len(idx1.codeCache))
	}
	for i := 0; i < 100; i++ {
		got, ok := app.resolveMarkdownCodeLink("pool.go:42")
		if !ok || got != "internal/client/pool.go#L42" {
			t.Fatalf("cached lookup mismatch: (%q, %v)", got, ok)
		}
	}
	if app.mdLinkIdx != idx1 {
		t.Fatal("expected repeated resolveMarkdownCodeLink calls to reuse mdLinkIdx without rebuilding")
	}

	// 4. Bumping diffFilesRev cleanly invalidates and rebuilds mdLinkIdx.
	app.diffFilesRev++
	idx2 := app.ensureMarkdownLinkIndex()
	if idx2 == nil || idx2 == idx1 {
		t.Fatal("expected diffFilesRev bump to rebuild mdLinkIdx")
	}
	if len(idx2.codeCache) != 0 {
		t.Fatalf("expected fresh codeCache on index rebuild, got %d entries", len(idx2.codeCache))
	}
}

func BenchmarkDesktopResolveMarkdownCodeLink(b *testing.B) {
	app, _, cleanup := seedHeavyLongSessionDesktopApp(b)
	defer cleanup()

	// Warm up mdLinkIdx once (mirrors steady-state scrolling/streaming frames).
	_, _ = app.resolveMarkdownCodeLink("internal/client/pool.go")
	_, _ = app.resolveMarkdownCodeLink("pool.go:42")
	_, _ = app.resolveMarkdownCodeLink("internal/pkg05/file_0125.go:18")
	_, _ = app.resolveMarkdownCodeLink("README.md")
	_, _ = app.resolveMarkdownCodeLink("unknown/nonexistent.go")

	mixedTokens := []string{
		"nil",
		"true",
		"ctx",
		"x = 1",
		"app.pool",
		"internal/client/pool.go",
		"pool.go:42",
		"internal/pkg05/file_0125.go:18",
		"README.md",
		"unknown/nonexistent.go",
	}

	b.Run("MixedWorkload", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, _ = app.resolveMarkdownCodeLink(mixedTokens[i%len(mixedTokens)])
		}
	})

	b.Run("PreFilterReject", func(b *testing.B) {
		nonPaths := []string{"nil", "true", "ctx", "x = 1", "colors.accent"}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, _ = app.resolveMarkdownCodeLink(nonPaths[i%len(nonPaths)])
		}
	})

	b.Run("CachedPathHit", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_, _ = app.resolveMarkdownCodeLink("pool.go:42")
		}
	})
}

func buildLargePerfMarkdownDoc() string {
	var sb strings.Builder
	sb.WriteString("# Architecture Performance Report\n\n")
	for sec := 1; sec <= 28; sec++ {
		fmt.Fprintf(&sb, "## Section %02d: Latency Analysis\n\n", sec)
		fmt.Fprintf(&sb, "Paragraph %02d details the rendering pipeline across `internal/client/pool.go` and `apps/desktop/internal/gui/timeline.go` while avoiding `nil` dereferences and unnecessary `Pool.Snapshot` clones across long conversations.\n\n", sec)

		// Include a fenced code block with blank lines inside (backtick and tilde alternating).
		if sec%3 == 1 {
			sb.WriteString("```go\n")
			fmt.Fprintf(&sb, "func section%02dCheck(n int) int {\n", sec)
			sb.WriteString("\t// Blank line inside fence must NEVER trigger a split:\n\n")
			for ln := 0; ln < 18; ln++ {
				fmt.Fprintf(&sb, "\tsum += computeMetric(%d, %d)\n", sec, ln)
			}
			sb.WriteString("\treturn sum\n}\n```\n\n")
		} else if sec%3 == 2 {
			sb.WriteString("~~~python\n")
			fmt.Fprintf(&sb, "def bench_section_%02d():\n", sec)
			sb.WriteString("    # Blank line inside tilde fence must NEVER split:\n\n")
			for ln := 0; ln < 18; ln++ {
				fmt.Fprintf(&sb, "    total += %d * %d\n", sec, ln)
			}
			sb.WriteString("    return total\n~~~\n\n")
		} else {
			// Nested triple-backticks inside a 4-backtick fence.
			sb.WriteString("````markdown\n")
			fmt.Fprintf(&sb, "Example snippet %02d:\n\n```go\nfmt.Println(%d)\n```\n\nTrailing note.\n", sec, sec)
			sb.WriteString("````\n\n")
		}

		// Include a GFM pipe table on even sections (including a tall 35-row table on sec == 6).
		if sec%2 == 0 {
			rows := 8
			if sec == 6 {
				rows = 35
			}
			sb.WriteString("| Metric | Before | After | Delta |\n")
			sb.WriteString("| --- | ---: | ---: | ---: |\n")
			for r := 1; r <= rows; r++ {
				fmt.Fprintf(&sb, "| sec%02d_row%02d | %dms | %dus | -99%% |\n", sec, r, r*12, r*3)
			}
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

func assertBalancedCodeFences(t *testing.T, chunkIdx int, chunk string) {
	t.Helper()
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	for _, line := range strings.Split(strings.ReplaceAll(chunk, "\r\n", "\n"), "\n") {
		if !inFence {
			if ch, n, ok := parseMarkdownFenceOpen(line); ok {
				inFence = true
				fenceChar = ch
				fenceLen = n
			}
		} else if isMarkdownFenceClose(line, fenceChar, fenceLen) {
			inFence = false
			fenceChar = 0
			fenceLen = 0
		}
	}
	if inFence {
		t.Fatalf("chunk %d ended with an unclosed %q fence (len=%d) — code fence was split in half!\nchunk:\n%s",
			chunkIdx, fenceChar, fenceLen, chunk)
	}
}

func nonBlankLines(s string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if !isBlankMarkdownLine(line) {
			out = append(out, line)
		}
	}
	return out
}

func TestSplitMarkdownIntoSafeBlocksAndChunkVirtualization(t *testing.T) {
	largeDoc := buildLargePerfMarkdownDoc()
	if len(largeDoc) < 20_000 {
		t.Fatalf("expected large test doc >= 20KB, got %d bytes", len(largeDoc))
	}

	chunks := splitMarkdownIntoSafeBlocks(largeDoc, largeMarkdownChunkTargetBytes)
	if len(chunks) < 4 {
		t.Fatalf("expected 20KB+ doc split into >= 4 chunks, got %d", len(chunks))
	}

	// 1. Every chunk must have balanced code fences (zero split fences).
	for ci, chunk := range chunks {
		assertBalancedCodeFences(t, ci, chunk)
	}

	// 2. All GFM tables must remain 100% intact across chunks (identical count & row counts).
	origTables := client.ExtractMarkdownTables(largeDoc)
	var chunkTables []protocol.MarkdownTable
	for _, chunk := range chunks {
		chunkTables = append(chunkTables, client.ExtractMarkdownTables(chunk)...)
	}
	if len(chunkTables) != len(origTables) {
		t.Fatalf("table count mismatch after splitting: got %d across chunks, want %d", len(chunkTables), len(origTables))
	}
	for i := range origTables {
		if len(chunkTables[i].Headers) != len(origTables[i].Headers) || len(chunkTables[i].Rows) != len(origTables[i].Rows) {
			t.Fatalf("table[%d] split or corrupted: got %dx%d, want %dx%d",
				i, len(chunkTables[i].Rows), len(chunkTables[i].Headers),
				len(origTables[i].Rows), len(origTables[i].Headers))
		}
	}

	// 3. All headings & every non-blank line must be preserved identically in order.
	origOutline := client.ExtractMarkdownOutline(largeDoc)
	var chunkOutline []protocol.OutlineHeading
	for _, chunk := range chunks {
		chunkOutline = append(chunkOutline, client.ExtractMarkdownOutline(chunk)...)
	}
	if len(chunkOutline) != len(origOutline) {
		t.Fatalf("heading count mismatch after splitting: got %d, want %d", len(chunkOutline), len(origOutline))
	}
	rejoined := strings.Join(chunks, "\n\n")
	if !slices.Equal(nonBlankLines(rejoined), nonBlankLines(largeDoc)) {
		t.Fatal("non-blank lines differ after splitting and rejoining chunks")
	}

	// 4. Single giant fenced code block or giant table stays intact as 1 chunk.
	giantFence := "```go\n" + strings.Repeat("x := compute()\n\n", 400) + "```\n"
	if got := splitMarkdownIntoSafeBlocks(giantFence, largeMarkdownChunkTargetBytes); len(got) != 1 {
		t.Fatalf("giant fenced code block must never split: got %d chunks", len(got))
	}
	giantTable := "| ColA | ColB |\n| --- | --- |\n" + strings.Repeat("| alpha | beta |\n", 400)
	if got := splitMarkdownIntoSafeBlocks(giantTable, largeMarkdownChunkTargetBytes); len(got) != 1 {
		t.Fatalf("giant GFM table must never split: got %d chunks", len(got))
	}

	// 5. Verify timelineRowItem virtualization: 2KB stays 1 row, 30KB completed AND
	// 30KB streaming (> 12 KiB) split into chunk rows; visual mode collapses.
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	short2KB := strings.Repeat("Short paragraph line for 2KB assistant reply.\n\n", 40) // ~1.9 KB
	if len(short2KB) >= largeMarkdownChunkThreshold {
		t.Fatalf("test setup: short2KB unexpectedly >= threshold (%d)", len(short2KB))
	}

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.Messages = []*timelineMessage{
		{ID: 1, Role: protocol.RoleUser, Content: "Give me a short summary", Done: true},
		{ID: 2, Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: short2KB, Done: true},
		{ID: 3, Role: protocol.RoleUser, Content: "Now give me the full 30KB report", Done: true},
		{ID: 4, Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: largeDoc, Done: false},
		{ID: 5, Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: largeDoc, Done: true},
	}

	rows := app.buildTimelineRowItems()
	if got := logicalTimelineRowCount(rows); got != 5 {
		t.Fatalf("logicalTimelineRowCount = %d, want 5", got)
	}
	// Msg 0 (user), Msg 1 (2KB done), Msg 2 (user) must each be 1 row.
	for msgIdx := 0; msgIdx <= 2; msgIdx++ {
		rIdx := timelineMsgToFirstRowIdx(rows, msgIdx)
		if rIdx != msgIdx || rows[rIdx].chunkCount != 1 || rows[rIdx].chunkIdx != 0 {
			t.Fatalf("msg %d expected single row at idx %d, got rowIdx=%d item=%+v", msgIdx, msgIdx, rIdx, rows[rIdx])
		}
	}
	// Msg 3 (30KB streaming > 12 KiB) must split into > 1 chunk rows.
	streamFirst := timelineMsgToFirstRowIdx(rows, 3)
	streamLast := timelineMsgToLastRowIdx(rows, 3)
	if streamFirst != 3 || streamLast <= streamFirst {
		t.Fatalf("expected msg 3 streaming 30KB split across multiple rows, got first=%d last=%d", streamFirst, streamLast)
	}
	streamChunks := rows[streamFirst].chunkCount
	if streamLast-streamFirst+1 != streamChunks {
		t.Fatalf("streaming chunk span mismatch: first=%d last=%d chunkCount=%d", streamFirst, streamLast, streamChunks)
	}
	for ci := 0; ci < streamChunks; ci++ {
		it := rows[streamFirst+ci]
		if it.msgID != 4 || it.chunkIdx != ci || it.chunkCount != streamChunks {
			t.Fatalf("streaming chunk row %d mismatch: %+v", ci, it)
		}
	}
	// Msg 4 (30KB completed) must split into > 1 chunked rows.
	firstChunkRow := timelineMsgToFirstRowIdx(rows, 4)
	lastChunkRow := timelineMsgToLastRowIdx(rows, 4)
	if firstChunkRow != streamLast+1 || lastChunkRow <= firstChunkRow {
		t.Fatalf("expected msg 4 split across multiple rows, got first=%d last=%d", firstChunkRow, lastChunkRow)
	}
	wantChunks := rows[firstChunkRow].chunkCount
	if lastChunkRow-firstChunkRow+1 != wantChunks {
		t.Fatalf("chunk span mismatch: first=%d last=%d chunkCount=%d", firstChunkRow, lastChunkRow, wantChunks)
	}
	for ci := 0; ci < wantChunks; ci++ {
		it := rows[firstChunkRow+ci]
		if it.msgID != 5 || it.chunkIdx != ci || it.chunkCount != wantChunks {
			t.Fatalf("chunk row %d mismatch: %+v", ci, it)
		}
		if gotMsg := timelineRowToMsgIdx(rows, firstChunkRow+ci); gotMsg != 4 {
			t.Fatalf("timelineRowToMsgIdx(%d) = %d, want 4", firstChunkRow+ci, gotMsg)
		}
	}
	// Outline heading lookup jumps into a later chunk for later sections.
	lastHeading := origOutline[len(origOutline)-1]
	if targetRow := app.timelineRowForOutlineHeading(4, lastHeading); targetRow <= firstChunkRow || targetRow > lastChunkRow {
		t.Fatalf("expected last outline heading %q to map to chunk row in (%d, %d], got %d",
			lastHeading.Title, firstChunkRow, lastChunkRow, targetRow)
	}

	// 6. Headless render of chunked timeline + cleanup of activeMarkdownViews on thread switch + zero hygiene violations.
	app.notifyTimeline()
	tt := ui.NewTester(app.View, 1380, 860)
	tt.Frame()
	// Scroll chunk 0 of msg 5 into view so its ViewElement mounts in activeMarkdownViews.
	app.timelineList.ScrollIntoView(firstChunkRow)
	tt.Frame()
	if app.activeMarkdownViews[5] == nil {
		t.Fatal("expected chunk 0 of msg 5 registered in activeMarkdownViews while mounted")
	}
	// Unmount msg 5 in-place (without thread switch) to prove ui.OnCleanup prunes activeMarkdownViews.
	th.Messages = th.Messages[:4]
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()
	if _, leaked := app.activeMarkdownViews[5]; leaked {
		t.Fatal("expected unmounted chunked message ViewElement pruned from activeMarkdownViews via ui.OnCleanup")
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

func TestCachedMarkdownMetaAndTableBlockCacheHitsAndInvalidation(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// 1. cachedMarkdownMeta fast paths, pointer hit, value hit, and invalidation on edit.
	plain := "Just a normal paragraph without pipes or headings."
	mPlain := app.cachedMarkdownMeta(plain, false)
	if mPlain.hasTables || mPlain.hasOutline || len(mPlain.outline) != 0 || len(mPlain.chunks) != 1 {
		t.Fatalf("unexpected plain meta: %+v", mPlain)
	}
	if app.mdMetaCache == nil || app.mdMetaCache.misses != 1 || app.mdMetaCache.hits != 0 {
		t.Fatalf("expected 1 miss / 0 hits, got %+v", app.mdMetaCache)
	}

	// Pointer-identical repeat hits without recomputation.
	mPlain2 := app.cachedMarkdownMeta(plain, false)
	if mPlain2 != mPlain || app.mdMetaCache.hits != 1 || app.mdMetaCache.misses != 1 {
		t.Fatalf("expected byPtr cache hit: hits=%d misses=%d", app.mdMetaCache.hits, app.mdMetaCache.misses)
	}

	// Fresh heap copy with identical content still hits via (length, hash) + exact string compare.
	plainCopy := string([]byte(plain))
	mPlain3 := app.cachedMarkdownMeta(plainCopy, false)
	if mPlain3.content != plain || app.mdMetaCache.hits != 2 || app.mdMetaCache.misses != 1 {
		t.Fatalf("expected hash+content cache hit: hits=%d misses=%d", app.mdMetaCache.hits, app.mdMetaCache.misses)
	}

	// Content change misses and computes tables + outline accurately.
	rich := "# Title\n\n## Breakdown\n\n| K | V |\n| --- | --- |\n| a | 1 |\n"
	mRich := app.cachedMarkdownMeta(rich, false)
	if !mRich.hasTables || !mRich.hasOutline || len(mRich.outline) != 2 {
		t.Fatalf("unexpected rich meta: hasTables=%v hasOutline=%v outline=%d", mRich.hasTables, mRich.hasOutline, len(mRich.outline))
	}
	if app.mdMetaCache.misses != 2 {
		t.Fatalf("expected misses=2 after content change, got %d", app.mdMetaCache.misses)
	}

	// 2. mdTableCache hits and exact invalidation on table content change.
	tblSrc1 := "| Region | Revenue |\n| --- | --- |\n| APAC | 128000 |\n"
	t1 := app.cachedMarkdownTables(tblSrc1)
	if len(t1) != 1 || len(t1[0].Rows) != 1 || t1[0].Rows[0][0] != "APAC" {
		t.Fatalf("unexpected extracted table 1: %+v", t1)
	}
	if app.mdTableCache == nil || app.mdTableCache.misses != 1 || app.mdTableCache.hits != 0 {
		t.Fatalf("expected table cache 1 miss / 0 hits, got misses=%d hits=%d", app.mdTableCache.misses, app.mdTableCache.hits)
	}

	t1Hit := app.cachedMarkdownTables(tblSrc1)
	t1CopyHit := app.cachedMarkdownTables(string([]byte(tblSrc1)))
	if len(t1Hit) != 1 || len(t1CopyHit) != 1 || app.mdTableCache.hits != 2 || app.mdTableCache.misses != 1 {
		t.Fatalf("expected 2 table cache hits / 1 miss, got hits=%d misses=%d", app.mdTableCache.hits, app.mdTableCache.misses)
	}

	tblSrc2 := "| Region | Revenue |\n| --- | --- |\n| APAC | 128000 |\n| EMEA | 96500 |\n"
	t2 := app.cachedMarkdownTables(tblSrc2)
	if len(t2) != 1 || len(t2[0].Rows) != 2 || t2[0].Rows[1][0] != "EMEA" {
		t.Fatalf("unexpected extracted table 2: %+v", t2)
	}
	if app.mdTableCache.misses != 2 {
		t.Fatalf("expected table cache miss on modified table, got misses=%d", app.mdTableCache.misses)
	}
}

func TestTimelineListItemsStructuralStabilityAndFocusSignal(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active smoke thread")
	}
	th.Messages = []*timelineMessage{
		{ID: 101, MsgKey: "u1", Role: protocol.RoleUser, Content: "Hello", Done: true},
		{ID: 102, MsgKey: "a1", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: "Streaming start", Done: false},
	}
	app.setFocusedMsgIdx(1)
	app.notifyTimeline()

	// Mount a minimal reactive harness mirroring renderChatPane's listItems memo with slices.Equal.
	downstreamNotifications := 0
	var latestRows []timelineRowItem
	tt := ui.NewTester(func() {
		listItems := ui.NewMemoFunc(func() []timelineRowItem {
			ensureString(&app.activeThreadIDSig).Get()
			if app.timelineListRev != nil {
				app.timelineListRev.Get()
			}
			app.timelineRev.Get()
			return app.buildTimelineRowItems()
		}, slices.Equal)
		ui.WatchFunc(listItems.Get, func(cur, _ []timelineRowItem) {
			downstreamNotifications++
			latestRows = cur
		}, nil)
		app.View()
	}, 1380, 720)
	tt.Frame()

	initialNotifications := downstreamNotifications
	if len(latestRows) != 3 || logicalTimelineRowCount(latestRows) != 2 || !latestRows[2].isLiveStatus {
		t.Fatalf("expected 3 initial timeline rows (2 logical messages + 1 live status tail row), got len=%d logical=%d rows=%+v",
			len(latestRows), logicalTimelineRowCount(latestRows), latestRows)
	}

	// 1. Streaming content deltas bump timelineRev, but slices.Equal suppresses downstream list resets!
	for i := 0; i < 20; i++ {
		th.Messages[1].Content += fmt.Sprintf(" token-%d", i)
		app.notifyTimeline()
		tt.Frame()
	}
	if downstreamNotifications != initialNotifications {
		t.Fatalf("streaming deltas unexpectedly notified listItems downstream (%d -> %d); would wipe ui.List height cache!",
			initialNotifications, downstreamNotifications)
	}

	// 2. Changing focus via setFocusedMsgIdx must NOT bump timelineRev and must NOT notify listItems!
	revBeforeFocus := app.timelineRev.Peek()
	app.setFocusedMsgIdx(0)
	tt.Frame()
	if app.timelineRev.Peek() != revBeforeFocus {
		t.Fatalf("setFocusedMsgIdx bumped timelineRev (%d -> %d)", revBeforeFocus, app.timelineRev.Peek())
	}
	if app.FocusedMessageIndex() != 0 || ensureInt(&app.focusedMsgIdxSig).Peek() != 0 {
		t.Fatalf("expected focusedMsgIdx=0 and focusedMsgIdxSig=0, got (%d, %d)",
			app.FocusedMessageIndex(), ensureInt(&app.focusedMsgIdxSig).Peek())
	}
	if downstreamNotifications != initialNotifications {
		t.Fatalf("focus change unexpectedly notified listItems downstream (%d -> %d)",
			initialNotifications, downstreamNotifications)
	}

	// 3. Adding a new message MUST notify listItems downstream so the new row mounts.
	th.Messages = append(th.Messages, &timelineMessage{
		ID:      103,
		MsgKey:  "u2",
		Role:    protocol.RoleUser,
		Content: "Follow-up prompt",
		Done:    true,
	})
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()
	if downstreamNotifications != initialNotifications+1 {
		t.Fatalf("expected exactly 1 downstream listItems notification on message append, got %d -> %d",
			initialNotifications, downstreamNotifications)
	}
	if len(latestRows) != 4 || logicalTimelineRowCount(latestRows) != 3 || !latestRows[3].isLiveStatus {
		t.Fatalf("expected 4 timeline rows (3 logical messages + 1 live status tail row) after append, got len=%d logical=%d rows=%+v",
			len(latestRows), logicalTimelineRowCount(latestRows), latestRows)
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

func TestSplitMarkdownIntoSafeBlocksHardenedAndSearchStreamingStability(t *testing.T) {
	// 1. Reference link definitions & footnotes never block chunking: definitions are
	// extracted once and appended to chunks containing references so links stay intact.
	linkRefLine := "[spec-link]: https://example.com/spec"
	refDoc := strings.Repeat("Refer to [design spec][spec-link] for architecture notes.\n\n", 140) + linkRefLine + "\n"
	refSplit := splitMarkdownIntoChunks(refDoc, largeMarkdownChunkTargetBytes)
	if len(refSplit.chunks) < 2 {
		t.Fatalf("document with reference link defs must split into chunks: got %d", len(refSplit.chunks))
	}
	if refSplit.linkDefsSuffix != linkRefLine {
		t.Fatalf("linkDefsSuffix = %q, want %q", refSplit.linkDefsSuffix, linkRefLine)
	}
	refEntry := &markdownChunksEntry{chunks: refSplit.chunks, linkDefsSuffix: refSplit.linkDefsSuffix}
	for ci := range refSplit.chunks {
		if !strings.Contains(refSplit.chunks[ci], "[spec-link]") {
			t.Fatalf("chunk %d unexpectedly lost its [spec-link] reference", ci)
		}
		disp := refEntry.chunkForDisplay(ci)
		if !strings.Contains(disp, linkRefLine) {
			t.Fatalf("chunk %d display text missing extracted link ref def:\n%s", ci, disp)
		}
	}
	if _, _, ok := parseMarkdownDefLine("[INFO]: Starting server"); ok {
		t.Fatal("[INFO]: Starting server is prose, not a Markdown link reference definition")
	}
	if _, _, ok := parseMarkdownDefLine("[Step 1]: Analyze"); ok {
		t.Fatal("[Step 1]: Analyze is prose, not a Markdown link reference definition")
	}
	if _, _, ok := parseMarkdownDefLine("[0]: 42"); ok {
		t.Fatal("[0]: 42 is prose, not a Markdown link reference definition")
	}

	fnDefLine := "[^1]: Measured over 1000 frames."
	fnDoc := strings.Repeat("This claim has a footnote[^1] explaining latency.\n\n", 140) + fnDefLine + "\n"
	fnSplit := splitMarkdownIntoChunks(fnDoc, largeMarkdownChunkTargetBytes)
	if len(fnSplit.chunks) < 2 {
		t.Fatalf("document with footnote defs must split into chunks: got %d", len(fnSplit.chunks))
	}
	if fnSplit.footnoteDefs["1"] == "" {
		t.Fatalf("footnoteDefs missing label 1: %+v", fnSplit.footnoteDefs)
	}
	fnEntry := &markdownChunksEntry{chunks: fnSplit.chunks, footnoteDefs: fnSplit.footnoteDefs}
	crossChunkFootnoteResolved := false
	for ci := range fnSplit.chunks {
		if !strings.Contains(fnSplit.chunks[ci], "[^1]") {
			t.Fatalf("chunk %d unexpectedly lost its [^1] footnote ref", ci)
		}
		disp := fnEntry.chunkForDisplay(ci)
		if !strings.Contains(disp, fnDefLine) {
			t.Fatalf("chunk %d display text missing footnote definition:\n%s", ci, disp)
		}
		if !strings.Contains(fnSplit.chunks[ci], fnDefLine) {
			crossChunkFootnoteResolved = true
		}
	}
	if !crossChunkFootnoteResolved {
		t.Fatal("expected at least one chunk to receive the cross-chunk footnote definition")
	}

	// 1b. Tight ordered lists split before top-level items (preserving numbering).
	orderedDoc := strings.Builder{}
	for i := 1; i <= 220; i++ {
		fmt.Fprintf(&orderedDoc, "%d. Item number %d with explanatory report prose.\n", i, i)
	}
	orderedChunks := splitMarkdownIntoSafeBlocks(orderedDoc.String(), largeMarkdownChunkTargetBytes)
	if len(orderedChunks) < 3 {
		t.Fatalf("tight ordered list must split into >= 3 chunks, got %d", len(orderedChunks))
	}
	if !slices.Equal(nonBlankLines(strings.Join(orderedChunks, "\n")), nonBlankLines(orderedDoc.String())) {
		t.Fatal("ordered list chunking altered non-blank lines")
	}
	for ci := 1; ci < len(orderedChunks); ci++ {
		firstLine := ""
		for _, ln := range strings.Split(orderedChunks[ci], "\n") {
			if !isBlankMarkdownLine(ln) {
				firstLine = ln
				break
			}
		}
		if !isTopLevelOrderedListItemLine(firstLine) {
			t.Fatalf("ordered chunk %d did not start with an ordered list item: %q", ci, firstLine)
		}
	}

	// 1c. CommonMark 0..3 leading space fence rule: 4-space indented ``` never opens a
	// top-level fence cut to EOF, so later sections still split cleanly.
	indentedFenceDoc := strings.Repeat("Paragraph block with enough prose for target splitting.\n\n", 70) +
		"    ```go\n    x := 1\n    ```\n\n" +
		strings.Repeat("Later paragraph block that must stay reachable after indented code.\n\n", 70)
	indentedChunks := splitMarkdownIntoSafeBlocks(indentedFenceDoc, largeMarkdownChunkTargetBytes)
	if len(indentedChunks) < 3 {
		t.Fatalf("4-space indented fence swallowed splitting: got %d chunks", len(indentedChunks))
	}
	if !slices.Equal(nonBlankLines(strings.Join(indentedChunks, "\n\n")), nonBlankLines(indentedFenceDoc)) {
		t.Fatal("indented fence document chunking altered non-blank lines")
	}
	if !strings.Contains(indentedChunks[len(indentedChunks)-1], "Later paragraph block that must stay reachable") {
		t.Fatal("later paragraphs were swallowed after 4-space indented ``` fence")
	}

	// 2. Display math ($$ and \[...\]), <details>, and blockquoted code fences never split internally.
	mathDoc := "$$\n" + strings.Repeat("x_i = a_i + b_i\n\n", 260) + "$$\n"
	if got := splitMarkdownIntoSafeBlocks(mathDoc, largeMarkdownChunkTargetBytes); len(got) != 1 {
		t.Fatalf("display math $$ block must never split internally: got %d chunks", len(got))
	}
	bracketMathDoc := "\\[\n" + strings.Repeat("y_i = c_i + d_i\n\n", 260) + "\\]\n"
	if got := splitMarkdownIntoSafeBlocks(bracketMathDoc, largeMarkdownChunkTargetBytes); len(got) != 1 {
		t.Fatalf("display math \\[...\\] block must never split internally: got %d chunks", len(got))
	}
	detailsDoc := "<details>\n<summary>Logs</summary>\n\n" + strings.Repeat("trace line\n\n", 260) + "</details>\n"
	if got := splitMarkdownIntoSafeBlocks(detailsDoc, largeMarkdownChunkTargetBytes); len(got) != 1 {
		t.Fatalf("<details> block must never split internally: got %d chunks", len(got))
	}
	quotedFenceDoc := "> ```go\n" + strings.Repeat("> func f() {}\n>\n", 260) + "> ```\n"
	if got := splitMarkdownIntoSafeBlocks(quotedFenceDoc, largeMarkdownChunkTargetBytes); len(got) != 1 {
		t.Fatalf("blockquoted code fence must never split internally: got %d chunks", len(got))
	}

	// 3. P2-5: computeMarkdownMetaBase detects blockquotes and <details> as hasRichBlocks.
	if computeMarkdownMetaBase("Plain paragraph with *emphasis* and `code`.").hasRichBlocks {
		t.Fatal("plain paragraph should not set hasRichBlocks")
	}
	if !computeMarkdownMetaBase("> [!NOTE]\n> Important notice").hasRichBlocks {
		t.Fatal("blockquote / alert must set hasRichBlocks=true")
	}
	if !computeMarkdownMetaBase("<details><summary>More</summary>body</details>").hasRichBlocks {
		t.Fatal("<details> HTML block must set hasRichBlocks=true")
	}
	if !computeMarkdownMetaBase("```go\n" + strings.Repeat("x := 1\n", 200) + "```").hasRichBlocks {
		t.Fatal("oversized code block must set hasRichBlocks=true so mdOpts windowed code renderer runs")
	}

	// 4. P3: extractFencedCodeBlocks detects indented & blockquoted fences.
	fencedSample := "  ```go\n  x := 1\n  ```\n\n> ```python\n> y = 2\n> ```\n"
	blocks := extractFencedCodeBlocks(fencedSample)
	if len(blocks) != 2 || !strings.Contains(blocks[0], "x := 1") || !strings.Contains(blocks[1], "y = 2") {
		t.Fatalf("expected 2 extracted blocks (indented go + blockquoted python), got %+v", blocks)
	}

	// 5. P2-2: Visual mode collapses chunks 1..N (no empty placeholder rows).
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	largeDoc := buildLargePerfMarkdownDoc()
	th.PendingApproval = nil
	th.Messages = []*timelineMessage{
		{ID: 801, MsgKey: "m-large", Role: protocol.RoleAssistant, Harness: protocol.HarnessOMP, Content: largeDoc, Done: true},
	}
	normalRows := app.buildTimelineRowItems()
	if len(normalRows) <= 2 {
		t.Fatalf("expected multi-chunk rows normally, got %d", len(normalRows))
	}
	app.vimEnabled = true
	app.setFocusedMsgIdx(0)
	app.timelineStartVisual(false)
	visualRows := app.buildTimelineRowItems()
	for _, r := range visualRows {
		if r.chunkIdx > 0 {
			t.Fatalf("expected Visual mode to collapse chunks 1..N, got row with chunkIdx=%d (%+v)", r.chunkIdx, r)
		}
	}
	app.timelineCancelVisual()

	// 6. P2-2: Streaming while timeline search is open must NOT tear down & recreate assistant body!
	streamMsg := &timelineMessage{
		ID:      802,
		MsgKey:  "m-stream-search",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessCodex,
		Content: "Initial streaming paragraph mentioning targetKeyword once.",
		Done:    false,
	}
	th.Messages = []*timelineMessage{streamMsg}
	th.Status = protocol.SessionRunning
	app.timelineSearchOpen = true
	ensureString(&app.timelineSearchQuery).Set("targetKeyword")
	app.planSteps = nil
	app.notifyAll()

	tt := ui.NewTester(app.View, 1380, 860)
	// Warm up search snippet pill & stream.
	tt.Frame()
	mvBefore := app.activeMarkdownViews[802]

	for i := 0; i < 6; i++ {
		madeBefore := tt.Stats().Made
		streamMsg.Content += fmt.Sprintf(" delta_%d", i)
		app.notifyTimeline()
		tt.Frame()
		// Updating stream text with search open must keep the exact same markdown.Stream instance!
		if app.activeMarkdownViews[802] != mvBefore {
			t.Fatalf("streaming delta %d with search open tore down and recreated markdown.Stream", i)
		}
		// Only the leaf search snippet pill (not the full markdown body) may update.
		if deltaMade := tt.Stats().Made - madeBefore; deltaMade > 12 {
			t.Fatalf("streaming delta %d with search open rebuilt too many nodes (deltaMade=%d)", i, deltaMade)
		}
	}
}

func TestChunkCacheLRUAndInstantColdRowBuild(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// 1. Cold row build uses the lightweight chunk-only cache and never computes heavy meta.
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	largeDoc := buildLargePerfMarkdownDoc()
	app.mdMetaCache = newMarkdownMetaCache(markdownMetaCacheMaxEntries)
	th.Messages = make([]*timelineMessage, 0, 6)
	for i := 0; i < 6; i++ {
		th.Messages = append(th.Messages, &timelineMessage{
			ID:      7000 + i,
			MsgKey:  fmt.Sprintf("cold-%d", i),
			Role:    protocol.RoleAssistant,
			Harness: protocol.HarnessOMP,
			Content: fmt.Sprintf("Intro %d\n\n%s", i, largeDoc),
			Done:    true,
		})
	}
	rows := app.buildTimelineRowItems()
	if len(rows) <= 6 {
		t.Fatalf("expected chunked rows for 6 large messages, got %d", len(rows))
	}
	if app.mdMetaCache.misses != 0 || app.mdMetaCache.hits != 0 {
		t.Fatalf("buildTimelineRowItems must not compute heavy Markdown meta: hits=%d misses=%d",
			app.mdMetaCache.hits, app.mdMetaCache.misses)
	}
	if app.mdMetaCache.chunkMisses == 0 {
		t.Fatal("expected chunk-only cache misses while building row items")
	}

	// Chunk cache pointer hit returns the exact cached entry.
	e1 := app.cachedMarkdownChunks(largeDoc, false)
	e2 := app.cachedMarkdownChunks(largeDoc, false)
	if e1 != e2 {
		t.Fatal("expected cachedMarkdownChunks pointer reuse hit")
	}

	// Row memoization returns the same backing slice across helper calls.
	memo1 := app.currentTimelineRowItems()
	memo2 := app.currentTimelineRowItems()
	if len(memo1) == 0 || len(memo2) == 0 || &memo1[0] != &memo2[0] {
		t.Fatal("expected currentTimelineRowItems to reuse the memoized row slice")
	}
	if first := app.timelineFirstRowForMsgIdx(2); first != timelineMsgToFirstRowIdx(memo1, 2) {
		t.Fatalf("timelineFirstRowForMsgIdx(2) = %d mismatch", first)
	}

	// 2. LRU (not FIFO) meta cache: accessing an older entry refreshes it before eviction.
	cache := newMarkdownMetaCache(8)
	cache.maxBytes = 1 << 30
	first := "alpha cache entry with unique content 0"
	second := "beta cache entry with unique content 1"
	cache.GetOrCompute(first, false)
	cache.GetOrCompute(second, false)
	for i := 2; i < 8; i++ {
		cache.GetOrCompute(fmt.Sprintf("gamma cache entry with unique content %d", i), false)
	}
	// Touch first (currently LRU tail after 8 inserts would evict first next).
	cache.GetOrCompute(first, false)
	cache.GetOrCompute("delta cache entry triggers eviction", false)
	if len(cache.entries) != 8 {
		t.Fatalf("expected cache bounded at 8 entries, got %d", len(cache.entries))
	}
	hitsBefore := cache.hits
	if got := cache.GetOrCompute(first, false); got == nil || cache.hits != hitsBefore+1 {
		t.Fatal("expected recently touched entry to survive LRU eviction and hit")
	}
	missesBefore := cache.misses
	cache.GetOrCompute(second, false)
	if cache.misses != missesBefore+1 {
		t.Fatal("expected least-recently-used entry to be evicted")
	}

	// 3. 1024-entry retention (replaces 256-entry FIFO thrashing): 600 distinct entries all stay cached.
	bigCache := newMarkdownMetaCache(markdownMetaCacheMaxEntries)
	if markdownMetaCacheMaxEntries != 1024 {
		t.Fatalf("markdownMetaCacheMaxEntries = %d, want 1024", markdownMetaCacheMaxEntries)
	}
	for i := 0; i < 600; i++ {
		bigCache.GetOrCompute(fmt.Sprintf("retention entry %d", i), false)
	}
	if len(bigCache.entries) != 600 {
		t.Fatalf("expected 600 entries retained in 1024-entry cache, got %d", len(bigCache.entries))
	}
	if bigCache.totalBytes > bigCache.maxBytes && len(bigCache.entries) > 1 {
		t.Fatalf("cache exceeded 32 MiB byte budget: %d > %d", bigCache.totalBytes, bigCache.maxBytes)
	}

	// 4. 32 MiB byte budget eviction.
	budget := newMarkdownMetaCache(1024)
	budget.maxBytes = 1024
	for i := 0; i < 10; i++ {
		budget.GetOrCompute(fmt.Sprintf("budgeted content %d %s", i, strings.Repeat("y", 200)), false)
	}
	if len(budget.entries) > 1 && budget.totalBytes > budget.maxBytes {
		t.Fatalf("byte budget not enforced: totalBytes=%d maxBytes=%d entries=%d",
			budget.totalBytes, budget.maxBytes, len(budget.entries))
	}

	// 5. Chunk cache LRU eviction/retention.
	chunkCache := newMarkdownMetaCache(3)
	chunkCache.maxBytes = 1 << 30
	ca := strings.Repeat("chunk alpha paragraph.\n\n", 80)
	cb := strings.Repeat("chunk beta paragraph.\n\n", 80)
	cc := strings.Repeat("chunk gamma paragraph.\n\n", 80)
	chunkCache.GetOrComputeChunks(ca)
	chunkCache.GetOrComputeChunks(cb)
	chunkCache.GetOrComputeChunks(cc)
	chunkCache.GetOrComputeChunks(ca) // touch ca
	chunkCache.GetOrComputeChunks(strings.Repeat("chunk delta paragraph.\n\n", 80))
	if len(chunkCache.chunkEntries) != 3 {
		t.Fatalf("expected chunk cache bounded at 3 entries, got %d", len(chunkCache.chunkEntries))
	}
	chunkHitsBefore := chunkCache.chunkHits
	chunkCache.GetOrComputeChunks(ca)
	if chunkCache.chunkHits != chunkHitsBefore+1 {
		t.Fatal("expected touched chunk cache entry to survive LRU eviction")
	}
	chunkMissesBefore := chunkCache.chunkMisses
	chunkCache.GetOrComputeChunks(cb)
	if chunkCache.chunkMisses != chunkMissesBefore+1 {
		t.Fatal("expected LRU chunk entry cb to be evicted")
	}
}

func TestTimelineRowSpacingZeroSeam(t *testing.T) {
	if Space4 != 16 || Space3 != 12 {
		t.Fatalf("spacing constants changed: Space4=%v Space3=%v", Space4, Space3)
	}
	if got := timelineRowTopGap(0, timelineRowItem{chunkIdx: 0}); got != 0 {
		t.Fatalf("row 0 top gap = %v, want 0", got)
	}
	if got := timelineRowTopGap(3, timelineRowItem{chunkIdx: 0}); got != Space4 {
		t.Fatalf("new message top gap = %v, want Space4(16)", got)
	}
	if got := timelineRowTopGap(3, timelineRowItem{chunkIdx: 2}); got != Space3 {
		t.Fatalf("continuation chunk top gap = %v, want Space3(12)", got)
	}
	if got := timelineRowTopGap(3, timelineRowItem{isLiveStatus: true}); got != Space4 {
		t.Fatalf("live status top gap = %v, want Space4(16)", got)
	}
}

func TestExtractFencedCodeBlocksQuoteStripAndIndentRules(t *testing.T) {
	md := strings.Join([]string{
		"    ```go",
		"    indented := 1",
		"    ```",
		"",
		"- item",
		"  ```python",
		"  print(1)",
		"  ```",
		"",
		"> ```bash",
		"> echo hi",
		"> ```",
	}, "\n")
	blocks := extractFencedCodeBlocks(md)
	if len(blocks) != 2 {
		t.Fatalf("expected exactly 2 fenced blocks (4-space top-level ignored; list and quote included), got %d: %+v", len(blocks), blocks)
	}
	if blocks[0] != "print(1)" {
		t.Errorf("list-indented block = %q, want %q", blocks[0], "print(1)")
	}
	if blocks[1] != "echo hi" {
		t.Errorf("blockquoted block = %q, want %q", blocks[1], "echo hi")
	}
}

func TestStreamingLargeMessageSettledChunkStability(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread")
	}
	largeDoc := buildLargePerfMarkdownDoc()
	msg := &timelineMessage{
		ID:      9101,
		MsgKey:  "stream-chunks",
		Role:    protocol.RoleAssistant,
		Harness: protocol.HarnessOMP,
		Content: largeDoc,
		Done:    false,
	}
	th.Messages = []*timelineMessage{msg}
	th.Status = protocol.SessionRunning
	app.notifyTimelineList()
	app.notifyTimeline()

	tt := ui.NewTester(app.View, 1380, 900)
	tt.Frame()
	app.timelineList.ScrollIntoView(app.timelineFirstRowForMsgIdx(0))
	tt.Frame()

	rowsBefore := app.buildTimelineRowItems()
	if rowsBefore[0].chunkCount <= 1 {
		t.Fatalf("expected 30KB streaming message to be chunked, got chunkCount=%d", rowsBefore[0].chunkCount)
	}
	mv0 := app.activeMarkdownViews[9101]
	if mv0 == nil {
		t.Fatal("expected settled chunk 0 View registered in activeMarkdownViews")
	}

	for i := 0; i < 3; i++ {
		msg.Content += fmt.Sprintf("\n\nStreaming delta %d %s", i, strings.Repeat("with more words to grow the tail. ", 40))
		app.notifyTimeline()
		tt.Frame()
		if app.activeMarkdownViews[9101] != mv0 {
			t.Fatalf("streaming delta %d remounted settled chunk 0 View (chunkCount grew)", i)
		}
	}
	rowsGrowing := app.buildTimelineRowItems()
	if rowsGrowing[0].chunkCount < rowsBefore[0].chunkCount {
		t.Fatalf("expected chunkCount to grow monotonically, before=%d after=%d", rowsBefore[0].chunkCount, rowsGrowing[0].chunkCount)
	}

	msg.Done = true
	app.notifyTimelineList()
	app.notifyTimeline()
	tt.Frame()
	if app.activeMarkdownViews[9101] != mv0 {
		t.Fatal("Done=true remounted settled chunk 0 View")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
}
