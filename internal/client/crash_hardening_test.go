package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestCompactSnapshotForMobileBoundsLargeAndMultiWorktreeDiffPatches(t *testing.T) {
	smallPatch := strings.Repeat("+small\n", 100)               // ~700 B (< 64 KiB)
	mediumPatch := strings.Repeat("+medium_line_payload\n", 2500) // ~52.5 KiB (< 64 KiB each; 6 of them exceed 256 KiB total)
	hugePatch := strings.Repeat("+huge_line_payload\n", 5000)     // ~95 KiB (> 64 KiB)

	diffs := map[string]protocol.DiffUpdatedPayload{
		"wt-small": {
			WorktreeID:     "wt-small",
			Patch:          smallPatch,
			Files:          []protocol.DiffFileStat{{Path: "small.go", Additions: 100}},
			TotalAdditions: 100,
		},
		"wt-huge": {
			WorktreeID:     "wt-huge",
			Patch:          hugePatch,
			Files:          []protocol.DiffFileStat{{Path: "huge.go", Additions: 5000}},
			TotalAdditions: 5000,
		},
		"wt-no-files": {
			WorktreeID:     "wt-no-files",
			Patch:          hugePatch,
			Files:          nil,
			TotalAdditions: 5000,
		},
	}
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("wt-med-%d", i)
		diffs[id] = protocol.DiffUpdatedPayload{
			WorktreeID:     id,
			Patch:          mediumPatch,
			Files:          []protocol.DiffFileStat{{Path: fmt.Sprintf("med_%d.go", i), Additions: 2500}},
			TotalAdditions: 2500,
		}
	}

	compacted := CompactSnapshotForMobile(StateSnapshot{Diffs: diffs})

	if got := compacted.Diffs["wt-small"]; got.Patch != smallPatch {
		t.Fatalf("expected small patch preserved inline, got len=%d", len(got.Patch))
	}
	if got := compacted.Diffs["wt-huge"]; got.Patch != "" || len(got.Files) != 1 || got.TotalAdditions != 5000 {
		t.Fatalf("expected huge patch omitted while keeping stats/files, got patchLen=%d files=%d add=%d", len(got.Patch), len(got.Files), got.TotalAdditions)
	}
	if got := compacted.Diffs["wt-no-files"]; got.Patch != hugePatch {
		t.Fatalf("expected patch preserved when Files slice is empty")
	}

	totalInlineWithFiles := 0
	for key, d := range compacted.Diffs {
		if key == "wt-no-files" {
			continue
		}
		totalInlineWithFiles += len(d.Patch)
	}
	if totalInlineWithFiles > mobileInlineDiffPatchTotalBudgetBytes {
		t.Fatalf("inline patch total %d exceeded budget %d", totalInlineWithFiles, mobileInlineDiffPatchTotalBudgetBytes)
	}
}

func TestRPCConnNotifyWorkerRecoversFromHandlerPanic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		stream := transport.NewWSStream(ws, protocol.TransportLocal, nil)
		defer stream.Close()

		for i := 1; i <= 2; i++ {
			n, _ := protocol.NewNotification("test.tick", map[string]int{"seq": i})
			b, _ := json.Marshal(n)
			_ = stream.WriteFrame(r.Context(), b)
		}
		time.Sleep(150 * time.Millisecond)
	}))
	defer srv.Close()

	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	stream := transport.NewWSStream(ws, protocol.TransportLocal, nil)

	var handled atomic.Int32
	done := make(chan struct{})
	conn := NewRPCConn(stream, func(method string, params json.RawMessage) {
		n := handled.Add(1)
		if n == 1 {
			panic("simulated notification handler panic")
		}
		close(done)
	}, nil)
	defer conn.Close()

	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("expected second notification after panic recovery, handled=%d", handled.Load())
	}
}

func TestPoolWorktreeSliceIsolationAndHostsSnapshotUnderRace(t *testing.T) {
	p := NewPool(PoolOptions{})
	defer p.Close()

	p.mu.Lock()
	p.proj.worktrees["proj-race"] = []protocol.WorktreeInfo{
		{ID: "wt-1", ProjectID: "proj-race", Branch: "main"},
		{ID: "wt-2", ProjectID: "proj-race", Branch: "feat"},
	}
	p.hosts["h1"] = &hostEntry{
		state: HostState{
			Host:      protocol.HostInfo{ID: "h1", Name: "box"},
			Phase:     PhaseLive,
			LastError: protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "err", map[string]any{"k": "v"}),
		},
	}
	p.hostOrder = []string{"h1"}
	p.mu.Unlock()

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			hs := p.Hosts()
			if len(hs) != 1 {
				t.Errorf("unexpected hosts len=%d", len(hs))
				return
			}
			_ = hs[0].LastError
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			p.mu.Lock()
			p.hosts["h1"].state.LastError = protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				"err2",
				map[string]any{"k": fmt.Sprintf("v-%d", i)},
			)
			p.mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			snap := p.Snapshot()
			for _, wt := range snap.Worktrees["proj-race"] {
				_ = wt.Additions
			}
		}
	}()
	wg.Wait()
}
