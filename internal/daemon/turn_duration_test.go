package daemon_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

type slowTurnDurationDriver struct {
	kind       protocol.HarnessKind
	turnWait   time.Duration
	reportedMs int64
}

func (d *slowTurnDurationDriver) Kind() protocol.HarnessKind { return d.kind }

func (d *slowTurnDurationDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: string(d.kind),
		Available:   true,
		Capabilities: protocol.Capabilities{
			CanSteer:       true,
			SupportsCancel: true,
		},
	}, nil
}

func (d *slowTurnDurationDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	return &slowTurnDurationHandle{
		kind:       d.kind,
		sink:       cfg.Sink,
		turnWait:   d.turnWait,
		reportedMs: d.reportedMs,
	}, nil
}

type slowTurnDurationHandle struct {
	kind       protocol.HarnessKind
	sink       adapter.EventSink
	turnWait   time.Duration
	reportedMs int64
}

func (h *slowTurnDurationHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *slowTurnDurationHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{CanSteer: true, SupportsCancel: true}
}
func (h *slowTurnDurationHandle) SetModel(context.Context, string) error               { return nil }
func (h *slowTurnDurationHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }
func (h *slowTurnDurationHandle) SteerTurn(context.Context, adapter.SteerRequest) error { return nil }
func (h *slowTurnDurationHandle) CancelTurn(context.Context, string) error             { return nil }
func (h *slowTurnDurationHandle) Close() error                                         { return nil }

func (h *slowTurnDurationHandle) StartTurn(_ context.Context, req adapter.TurnRequest) error {
	go func() {
		_ = h.sink.Emit(context.Background(), protocol.EventTurnStarted, req.TurnID, protocol.TurnStartedPayload{
			TurnID:  req.TurnID,
			Prompt:  req.Prompt,
			Harness: h.kind,
		})
		if h.turnWait > 0 {
			time.Sleep(h.turnWait)
		}
		_ = h.sink.Emit(context.Background(), protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "msg-" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   "Finished.",
		})
		_ = h.sink.Emit(context.Background(), protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
			DurationMs: h.reportedMs,
			Harness:    h.kind,
			Usage: &protocol.TokenUsage{
				InputTokens:  1000,
				OutputTokens: 200,
			},
		})
	}()
	return nil
}

func TestDaemonTurnCompletedEndToEndWallDuration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	homeDir := filepath.Join(t.TempDir(), "skein-home")
	repoRoot := initGitRepo(t)

	// Adapter intentionally reports a shorter internal sub-call DurationMs (10ms)
	// while real wall time from StartTurn to TurnCompleted is >= 120ms.
	drv := &slowTurnDurationDriver{
		kind:       protocol.HarnessCodex,
		turnWait:   120 * time.Millisecond,
		reportedMs: 10,
	}

	_, _ = startTestServer(t, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-dur-e2e",
		HostName:       "dur-box",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{drv},
	})

	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}
	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "dur-proj")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	wts, err := pool.ListWorktrees(ctx, hs.Host.ID, proj.ID)
	if err != nil || len(wts) == 0 {
		t.Fatalf("ListWorktrees: %v (len=%d)", err, len(wts))
	}
	sess, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wts[0].ID,
		Title:      "Wall duration test",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "Measure total duration",
	}, ""); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	var gotMetrics *client.TurnMetrics
	for time.Now().Before(deadline) {
		snap := pool.Snapshot()
		if tl := snap.Timelines[sess.ID]; tl != nil {
			for tid, ts := range tl.Turns {
				if !ts.Completed {
					continue
				}
				items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, false)
				for i := range items {
					if items[i].Kind == client.TimelineKindAssistantTurn && items[i].TurnID == tid {
						gotMetrics = items[i].TurnMetrics
					}
				}
				if gotMetrics != nil {
					break
				}
			}
			if gotMetrics != nil {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	if gotMetrics == nil {
		t.Fatalf("timed out waiting for completed TurnMetrics on session %s", sess.ID)
	}
	if gotMetrics.DurationMs < 100 {
		t.Fatalf("expected end-to-end wall DurationMs >= 100ms, got %dms (%+v)", gotMetrics.DurationMs, gotMetrics)
	}
	if compact := client.FormatTurnMetricsCompactLine(gotMetrics, "zh-CN"); compact == "" {
		t.Fatalf("expected non-empty compact line for %+v", gotMetrics)
	}
}
