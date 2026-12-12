package daemon_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

type titleTestDriver struct {
	mu           sync.Mutex
	emittedTitle string
	handles      map[string]*titleTestHandle
}

func (d *titleTestDriver) Kind() protocol.HarnessKind { return protocol.HarnessAntigravity }

func (d *titleTestDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{Kind: protocol.HarnessAntigravity, DisplayName: "Antigravity", Available: true}, nil
}

func (d *titleTestDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handles == nil {
		d.handles = make(map[string]*titleTestHandle)
	}
	h := &titleTestHandle{
		sessionID:    cfg.SessionID,
		sink:         cfg.Sink,
		emittedTitle: d.emittedTitle,
	}
	d.handles[cfg.SessionID] = h
	return h, nil
}

type titleTestHandle struct {
	sessionID    string
	sink         adapter.EventSink
	emittedTitle string
}

func (h *titleTestHandle) Kind() protocol.HarnessKind { return protocol.HarnessAntigravity }

func (h *titleTestHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{CanSteer: true, SupportsCancel: true}
}

func (h *titleTestHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	if h.emittedTitle != "" && h.sink != nil {
		_ = h.sink.Emit(ctx, protocol.EventSessionUpdated, "", protocol.Session{
			ID:      h.sessionID,
			Title:   h.emittedTitle,
			Harness: protocol.HarnessAntigravity,
		})
	}
	if h.sink != nil {
		_ = h.sink.Emit(ctx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
		})
	}
	return nil
}

func (h *titleTestHandle) SteerTurn(context.Context, adapter.SteerRequest) error    { return nil }
func (h *titleTestHandle) CancelTurn(context.Context, string) error                 { return nil }
func (h *titleTestHandle) SetModel(context.Context, string) error               { return nil }
func (h *titleTestHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }
func (h *titleTestHandle) Close() error                                         { return nil }

func newTitleTestOrchestrator(t *testing.T, defaultLocale string, drv adapter.Driver) (*daemon.Orchestrator, *store.Store, protocol.Project) {
	t.Helper()
	ctx := context.Background()
	tmp := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(tmp, "state.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	hub := daemon.NewEventHub(64)
	approvals := daemon.NewApprovalQueue(st, hub)
	orch := daemon.NewOrchestrator(daemon.OrchestratorConfig{
		HomeDir:       tmp,
		HostID:        "local",
		DefaultLocale: defaultLocale,
		Store:         st,
		Hub:           hub,
		Approvals:     approvals,
		Drivers:       []adapter.Driver{drv},
	})
	t.Cleanup(func() { _ = orch.Close() })

	proj := protocol.Project{
		ID:            "proj_title",
		HostID:        "local",
		Name:          "skein",
		RootPath:      tmp,
		DefaultBranch: "main",
		CreatedAt:     time.Now().UTC(),
		UpdatedAt:     time.Now().UTC(),
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	return orch, st, proj
}

func TestSessionAutoNamingFollowsSystemLocaleAndUserRenameLock(t *testing.T) {
	ctx := context.Background()

	// 1. zh-CN locale: default placeholder is Chinese, prompt auto-names in Chinese,
	//    and upstream English "File Link UI Optimization" / "Casual Greeting" is rejected.
	zhDrv := &titleTestDriver{emittedTitle: "File Link UI Optimization"}
	orchZh, stZh, projZh := newTitleTestOrchestrator(t, protocol.LocaleZhCN, zhDrv)

	sessZh, err := orchZh.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: projZh.ID,
		Harness:   protocol.HarnessAntigravity,
		Locale:    protocol.LocaleZhCN,
	})
	if err != nil {
		t.Fatalf("CreateSession(zh): %v", err)
	}
	if sessZh.Title != protocol.DefaultTitleZhCN {
		t.Fatalf("initial zh placeholder = %q, want %q", sessZh.Title, protocol.DefaultTitleZhCN)
	}

	// Turn 1 is a casual greeting ("你好"), followed by upstream English "Casual Greeting" -> stays "你好".
	zhDrv.handles[sessZh.ID].emittedTitle = "Casual Greeting"
	if _, err := orchZh.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sessZh.ID,
		Prompt:    "你好",
	}, ""); err != nil {
		t.Fatalf("StartTurn(greeting): %v", err)
	}
	got, err := stZh.GetSession(ctx, sessZh.ID)
	if err != nil {
		t.Fatalf("GetSession after greeting: %v", err)
	}
	if got.Title != "你好" {
		t.Fatalf("title after greeting turn = %q, want %q", got.Title, "你好")
	}

	// Turn 2 brings a substantive Chinese task; greeting upgrades cleanly and English upstream title is rejected.
	zhDrv.handles[sessZh.ID].emittedTitle = "File Link UI Optimization"
	if _, err := orchZh.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sessZh.ID,
		Prompt:    "渲染再优化一下，像文件链接应该是超链接形式",
	}, ""); err != nil {
		t.Fatalf("StartTurn(task): %v", err)
	}
	got, err = stZh.GetSession(ctx, sessZh.ID)
	if err != nil {
		t.Fatalf("GetSession after task: %v", err)
	}
	if got.Title != "渲染再优化一下，像文件链接应该是超链接形式" {
		t.Fatalf("title after zh task = %q, want Chinese prompt title", got.Title)
	}

	// A genuine Chinese upstream title IS accepted to refine the auto-title.
	zhDrv.handles[sessZh.ID].emittedTitle = "文件链接超链接优化"
	if _, err := orchZh.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sessZh.ID,
		Prompt:    "继续微调一下间距",
	}, ""); err != nil {
		t.Fatalf("StartTurn(zh upstream): %v", err)
	}
	got, err = stZh.GetSession(ctx, sessZh.ID)
	if err != nil {
		t.Fatalf("GetSession after zh upstream: %v", err)
	}
	if got.Title != "文件链接超链接优化" {
		t.Fatalf("title after zh upstream = %q, want %q", got.Title, "文件链接超链接优化")
	}

	// Manual RenameSession locks the title so subsequent upstream titles never overwrite it.
	if _, err := orchZh.RenameSession(ctx, sessZh.ID, "手动固定标题"); err != nil {
		t.Fatalf("RenameSession: %v", err)
	}
	zhDrv.handles[sessZh.ID].emittedTitle = "另一个自动中文标题"
	if _, err := orchZh.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sessZh.ID,
		Prompt:    "再来一轮",
	}, ""); err != nil {
		t.Fatalf("StartTurn(after rename): %v", err)
	}
	got, err = stZh.GetSession(ctx, sessZh.ID)
	if err != nil {
		t.Fatalf("GetSession after rename lock: %v", err)
	}
	if got.Title != "手动固定标题" {
		t.Fatalf("user-renamed title overwritten: got %q, want %q", got.Title, "手动固定标题")
	}

	// 2. en-US locale: default placeholder is English, and English upstream title IS accepted even for a Chinese prompt.
	enDrv := &titleTestDriver{emittedTitle: "File Link UI Optimization"}
	orchEn, stEn, projEn := newTitleTestOrchestrator(t, protocol.LocaleEnUS, enDrv)

	sessEn, err := orchEn.CreateSession(ctx, protocol.CreateSessionParams{
		ProjectID: projEn.ID,
		Harness:   protocol.HarnessAntigravity,
		Locale:    protocol.LocaleEnUS,
	})
	if err != nil {
		t.Fatalf("CreateSession(en): %v", err)
	}
	if sessEn.Title != protocol.DefaultTitleEnUS {
		t.Fatalf("initial en placeholder = %q, want %q", sessEn.Title, protocol.DefaultTitleEnUS)
	}
	if _, err := orchEn.StartTurn(ctx, protocol.StartTurnParams{
		SessionID: sessEn.ID,
		Prompt:    "渲染再优化一下，像文件链接应该是超链接形式",
	}, ""); err != nil {
		t.Fatalf("StartTurn(en): %v", err)
	}
	gotEn, err := stEn.GetSession(ctx, sessEn.ID)
	if err != nil {
		t.Fatalf("GetSession(en): %v", err)
	}
	if gotEn.Title != "File Link UI Optimization" {
		t.Fatalf("en-US session title = %q, want %q", gotEn.Title, "File Link UI Optimization")
	}
}
