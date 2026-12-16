package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type mockQuotaHost struct {
	mu         sync.Mutex
	hostID     string
	hostName   string
	token      string
	lastParams protocol.UsageQuotasParams
	calls      int
	handler    func(params protocol.UsageQuotasParams) (any, *protocol.RPCError)
	pushCh     chan protocol.UsageQuotasUpdatedPayload
}

func startMockQuotaWSServer(t *testing.T, m *mockQuotaHost) string {
	t.Helper()
	if m.pushCh == nil {
		m.pushCh = make(chan protocol.UsageQuotasUpdatedPayload, 8)
	}
	mux := http.NewServeMux()
	mux.Handle("/ws", transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(m.token),
		func(ctx context.Context, stream transport.Stream) {
			var writeMu sync.Mutex
			writeFrame := func(raw []byte) error {
				writeMu.Lock()
				defer writeMu.Unlock()
				return stream.WriteFrame(ctx, raw)
			}

			done := make(chan struct{})
			defer close(done)
			go func() {
				for {
					select {
					case <-ctx.Done():
						return
					case <-done:
						return
					case payload := <-m.pushCh:
						notif, err := protocol.NewNotification(protocol.NotifyUsageQuotasUpdated, payload)
						if err != nil {
							continue
						}
						raw, err := json.Marshal(notif)
						if err != nil {
							continue
						}
						_ = writeFrame(raw)
					}
				}
			}()

			for {
				raw, err := stream.ReadFrame(ctx)
				if err != nil {
					return
				}
				var req protocol.Request
				if err := json.Unmarshal(raw, &req); err != nil || req.ID == nil {
					continue
				}
				var resp *protocol.Response
				switch req.Method {
				case protocol.MethodAuthHandshake:
					name := m.hostName
					if name == "" {
						name = m.hostID
					}
					resp, _ = protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
						HostID:        m.hostID,
						HostName:      name,
						DaemonVersion: "0.2.0",
						SchemaVersion: protocol.SchemaVersion,
						CurrentSeq:    0,
						ZeroTelemetry: true,
					})
				case protocol.MethodEventsSubscribe:
					resp, _ = protocol.NewResponse(*req.ID, map[string]any{"ok": true})
				case protocol.MethodUsageQuotas:
					var p protocol.UsageQuotasParams
					_ = json.Unmarshal(req.Params, &p)
					m.mu.Lock()
					m.lastParams = p
					m.calls++
					fn := m.handler
					m.mu.Unlock()
					if fn == nil {
						resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, "no handler", nil))
					} else {
						res, rpcErr := fn(p)
						if rpcErr != nil {
							resp = protocol.NewErrorResponse(*req.ID, rpcErr)
						} else {
							resp, _ = protocol.NewResponse(*req.ID, res)
						}
					}
				default:
					resp = protocol.NewErrorResponse(*req.ID, protocol.NewRPCError(protocol.CodeMethodNotFound, protocol.ErrMethodNotFound, req.Method, nil))
				}
				out, _ := json.Marshal(resp)
				if wErr := writeFrame(out); wErr != nil {
					return
				}
			}
		},
	))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"
}

func connectMockQuotaHost(t *testing.T, pool *client.Pool, m *mockQuotaHost) {
	t.Helper()
	wsURL := startMockQuotaWSServer(t, m)
	name := m.hostName
	if name == "" {
		name = m.hostID
	}
	if err := pool.AddHost(protocol.HostInfo{
		ID:      m.hostID,
		Name:    name,
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, m.token); err != nil {
		t.Fatalf("AddHost(%s): %v", m.hostID, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, m.hostID); err != nil {
		t.Fatalf("ConnectHost(%s): %v", m.hostID, err)
	}
}

func TestPoolGetUsageQuotasAndLivePushProjection(t *testing.T) {
	now := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	resetAt := now.Add(4 * time.Hour)

	wrappedMode := false
	hostA := &mockQuotaHost{
		hostID:   "host-q1",
		hostName: "Alpha Workstation",
		token:    "tok-q1",
		handler: func(p protocol.UsageQuotasParams) (any, *protocol.RPCError) {
			entries := []protocol.UsageQuotaEntry{
				{
					ID:           "agy",
					HostID:       "daemon-self",
					Harness:      protocol.HarnessAntigravity,
					DisplayName:  "Antigravity",
					AccountLabel: "bob@example.com",
					Status:       protocol.QuotaStatusReady,
					Source:       protocol.QuotaSourceAgyCLI,
					Windows:      nil, // must be normalized to non-nil empty slice
					FetchedAt:    &now,
				},
				{
					ID:           "codex",
					HostID:       "daemon-self",
					Harness:      protocol.HarnessCodex,
					DisplayName:  "Codex CLI",
					AccountLabel: "alice@example.com",
					Plan:         "Plus",
					Status:       protocol.QuotaStatusReady,
					Source:       protocol.QuotaSourceCodexRPC,
					Windows: []protocol.UsageQuotaWindow{{
						ID:               "5h",
						Label:            "5h",
						UsedPercent:      20,
						RemainingPercent: 80,
						HasPercent:       true,
						ResetsAt:         &resetAt,
						Status:           protocol.QuotaWindowOK,
					}},
					FetchedAt: &now,
				},
			}
			if p.Harness != "" {
				var filtered []protocol.UsageQuotaEntry
				for _, e := range entries {
					if e.Harness == p.Harness {
						e.Windows = []protocol.UsageQuotaWindow{{
							ID:               "5h",
							Label:            "5h",
							UsedPercent:      55,
							RemainingPercent: 45,
							HasPercent:       true,
							ResetsAt:         &resetAt,
							Status:           protocol.QuotaWindowOK,
						}}
						filtered = append(filtered, e)
					}
				}
				entries = filtered
			}
			res := protocol.UsageQuotasResult{
				HostID:      "daemon-self",
				Entries:     entries,
				GeneratedAt: now,
			}
			if wrappedMode {
				return map[string]any{"quotas": res}, nil
			}
			return res, nil
		},
	}

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })

	var subCount atomic.Int32
	unsub := pool.Subscribe(func() { subCount.Add(1) })
	defer unsub()

	connectMockQuotaHost(t, pool, hostA)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1. Direct GetUsageQuotas normalizes hostID/hostName, brand, masked label, canonical order, and projects into HostState.
	res, err := pool.GetUsageQuotas(ctx, "host-q1", protocol.UsageQuotasParams{})
	if err != nil {
		t.Fatalf("GetUsageQuotas: %v", err)
	}
	if res.HostID != "host-q1" || len(res.Entries) != 2 {
		t.Fatalf("unexpected GetUsageQuotas result: %+v", res)
	}
	if res.Entries[0].Harness != protocol.HarnessCodex || res.Entries[1].Harness != protocol.HarnessAntigravity {
		t.Fatalf("expected canonical sort codex -> agy, got %q -> %q", res.Entries[0].Harness, res.Entries[1].Harness)
	}
	if res.Entries[0].HostID != "host-q1" || res.Entries[0].HostName != "Alpha Workstation" || res.Entries[0].Brand != protocol.BrandCodex {
		t.Fatalf("unexpected entry stamping: %+v", res.Entries[0])
	}
	if res.Entries[0].AccountLabel != "a***@example.com" || res.Entries[1].Windows == nil {
		t.Fatalf("expected masked label & non-nil windows: %+v", res.Entries)
	}

	snap := pool.Snapshot()
	hs, ok := snap.HostByID("host-q1")
	if !ok || hs.UsageQuotas == nil || len(hs.UsageQuotas.Entries) != 2 {
		t.Fatalf("expected HostState.UsageQuotas projected, got %+v", hs.UsageQuotas)
	}
	// Verify deep-copy isolation in Snapshot().
	hs.UsageQuotas.Entries[0].Windows[0].RemainingPercent = 1
	snap2 := pool.Snapshot()
	hs2, _ := snap2.HostByID("host-q1")
	if hs2.UsageQuotas.Entries[0].Windows[0].RemainingPercent != 80 {
		t.Fatalf("Snapshot() aliased HostState.UsageQuotas")
	}

	// 2. Wrapped response + filtered single-harness update preserves other harnesses in HostState.UsageQuotas.
	wrappedMode = true
	filtered, err := pool.GetUsageQuotas(ctx, "host-q1", protocol.UsageQuotasParams{
		Harness:      protocol.HarnessCodex,
		ForceRefresh: true,
	})
	if err != nil {
		t.Fatalf("GetUsageQuotas(filtered): %v", err)
	}
	if len(filtered.Entries) != 1 || filtered.Entries[0].Windows[0].RemainingPercent != 45 {
		t.Fatalf("unexpected filtered result: %+v", filtered)
	}
	hs3, _ := pool.Snapshot().HostByID("host-q1")
	if len(hs3.UsageQuotas.Entries) != 2 || hs3.UsageQuotas.Entries[0].Windows[0].RemainingPercent != 45 || hs3.UsageQuotas.Entries[1].Harness != protocol.HarnessAntigravity {
		t.Fatalf("filtered query should preserve other harnesses in HostState.UsageQuotas: %+v", hs3.UsageQuotas.Entries)
	}

	// 3. NotifyUsageQuotasUpdated pushes live updates straight into HostState.UsageQuotas and notifies subscribers.
	beforeSubs := subCount.Load()
	hostA.pushCh <- protocol.UsageQuotasUpdatedPayload{
		HostID: "daemon-self",
		Entries: []protocol.UsageQuotaEntry{{
			ID:           "codex",
			Harness:      protocol.HarnessCodex,
			DisplayName:  "Codex CLI",
			AccountLabel: "live@example.com",
			Status:       protocol.QuotaStatusReady,
			Source:       protocol.QuotaSourceCodexLive,
			Windows: []protocol.UsageQuotaWindow{{
				ID:               "5h",
				Label:            "5h",
				UsedPercent:      90,
				RemainingPercent: 10,
				HasPercent:       true,
				Status:           protocol.QuotaWindowWarning,
			}},
			FetchedAt: &now,
		}},
		GeneratedAt: now.Add(time.Minute),
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := pool.Snapshot().HostByID("host-q1")
		if cur.UsageQuotas != nil && len(cur.UsageQuotas.Entries) == 1 && cur.UsageQuotas.Entries[0].Source == protocol.QuotaSourceCodexLive {
			if cur.UsageQuotas.HostID != "host-q1" || cur.UsageQuotas.Entries[0].HostName != "Alpha Workstation" || cur.UsageQuotas.Entries[0].AccountLabel != "l***@example.com" {
				t.Fatalf("pushed notification missing host stamping/masking: %+v", cur.UsageQuotas)
			}
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if subCount.Load() <= beforeSubs {
		t.Fatalf("expected NotifyUsageQuotasUpdated to notify subscribers")
	}

	// 4. Invalid harness rejected with CodeInvalidParams before hitting wire.
	if _, err := pool.GetUsageQuotas(ctx, "host-q1", protocol.UsageQuotasParams{Harness: "invalid"}); err == nil {
		t.Fatalf("expected invalid harness error")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams {
			t.Fatalf("expected CodeInvalidParams, got %T (%v)", err, err)
		}
	}
}

func TestPoolGetAllHostsUsageQuotas(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	t.Cleanup(func() { _ = pool.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 0 hosts -> empty non-nil result.
	empty, err := pool.GetAllHostsUsageQuotas(ctx, protocol.UsageQuotasParams{})
	if err != nil {
		t.Fatalf("GetAllHostsUsageQuotas(0 hosts): %v", err)
	}
	if empty.Entries == nil || len(empty.Entries) != 0 {
		t.Fatalf("expected empty non-nil entries, got %+v", empty)
	}

	hostB := &mockQuotaHost{
		hostID:   "host-b",
		hostName: "Beta Server",
		token:    "tok-b",
		handler: func(protocol.UsageQuotasParams) (any, *protocol.RPCError) {
			return protocol.UsageQuotasResult{
				Refreshing: true,
				Entries: []protocol.UsageQuotaEntry{
					{ID: "omp-b", Harness: protocol.HarnessOMP, DisplayName: "Anthropic", Status: protocol.QuotaStatusReady, Refreshing: true, Windows: []protocol.UsageQuotaWindow{}},
					{ID: "codex-b", Harness: protocol.HarnessCodex, DisplayName: "Codex", Status: protocol.QuotaStatusReady, Windows: []protocol.UsageQuotaWindow{}},
				},
				GeneratedAt: now,
			}, nil
		},
	}
	hostA := &mockQuotaHost{
		hostID:   "host-a",
		hostName: "Alpha Laptop",
		token:    "tok-a",
		handler: func(protocol.UsageQuotasParams) (any, *protocol.RPCError) {
			return protocol.UsageQuotasResult{
				Entries: []protocol.UsageQuotaEntry{
					{ID: "codex-a", Harness: protocol.HarnessCodex, DisplayName: "Codex", Status: protocol.QuotaStatusReady, Windows: []protocol.UsageQuotaWindow{}},
				},
				GeneratedAt: now,
			}, nil
		},
	}
	connectMockQuotaHost(t, pool, hostB)
	connectMockQuotaHost(t, pool, hostA)

	all, err := pool.GetAllHostsUsageQuotas(ctx, protocol.UsageQuotasParams{})
	if err != nil {
		t.Fatalf("GetAllHostsUsageQuotas(2 hosts): %v", err)
	}
	if all.HostID != "" || !all.Refreshing || len(all.Entries) != 3 {
		t.Fatalf("unexpected merged all-hosts result: %+v", all)
	}
	// Canonical sort: codex (Alpha Laptop) -> codex (Beta Server) -> omp (Beta Server)
	if all.Entries[0].ID != "codex-a" || all.Entries[1].ID != "codex-b" || all.Entries[2].ID != "omp-b" {
		t.Fatalf("unexpected merged entry order: [%s, %s, %s]", all.Entries[0].ID, all.Entries[1].ID, all.Entries[2].ID)
	}
}

func TestMergeUsageQuotasFilterAndCountdown(t *testing.T) {
	now := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)

	merged := client.MergeUsageQuotas(
		now,
		protocol.UsageQuotasResult{
			HostID: "h2",
			Entries: []protocol.UsageQuotaEntry{
				{ID: "oc-2", HostName: "Zeta", Harness: protocol.HarnessOpenCode, DisplayName: "OpenCode", Status: protocol.QuotaStatusUnsupported},
				{ID: "dr-2", HostName: "Zeta", Harness: protocol.HarnessDroid, DisplayName: "Droid", Status: protocol.QuotaStatusUnsupported},
				{ID: "omp-b", HostName: "Alpha", Harness: protocol.HarnessOMP, DisplayName: "GitHub Copilot", Status: protocol.QuotaStatusUnsupported},
				{ID: "omp-a", HostName: "Alpha", Harness: protocol.HarnessOMP, DisplayName: "Anthropic", Status: protocol.QuotaStatusReady},
			},
		},
		protocol.UsageQuotasResult{
			HostID:     "h1",
			Refreshing: true,
			Entries: []protocol.UsageQuotaEntry{
				{ID: "agy-1", HostName: "Alpha", Harness: protocol.HarnessAntigravity, DisplayName: "Antigravity", Status: protocol.QuotaStatusUnavailable},
				{ID: "codex-2", HostName: "Beta", Harness: protocol.HarnessCodex, DisplayName: "Codex", Status: protocol.QuotaStatusReady},
				{ID: "codex-1", HostName: "Alpha", Harness: protocol.HarnessCodex, DisplayName: "Codex", Status: protocol.QuotaStatusReady},
			},
		},
	)
	if !merged.Refreshing || merged.HostID != "" || len(merged.Entries) != 7 {
		t.Fatalf("unexpected MergeUsageQuotas: refreshing=%v hostID=%q len=%d", merged.Refreshing, merged.HostID, len(merged.Entries))
	}
	wantOrder := []string{"codex-1", "codex-2", "agy-1", "omp-a", "omp-b", "dr-2", "oc-2"}
	for i, wantID := range wantOrder {
		if merged.Entries[i].ID != wantID {
			t.Fatalf("merged.Entries[%d].ID = %q, want %q", i, merged.Entries[i].ID, wantID)
		}
		if merged.Entries[i].Windows == nil {
			t.Fatalf("merged.Entries[%d].Windows must be non-nil", i)
		}
	}

	// FilterUsageQuotaEntries unfiltered: hides unavailable (agy-1), moves 0-window droid/opencode unsupported into unsupportedHarnesses, keeps omp unsupported visible!
	visible, unsupported := client.FilterUsageQuotaEntries(merged.Entries, "")
	if len(visible) != 4 {
		t.Fatalf("unfiltered visible len = %d, want 4 (%+v)", len(visible), visible)
	}
	wantVisible := []string{"codex-1", "codex-2", "omp-a", "omp-b"}
	for i, id := range wantVisible {
		if visible[i].ID != id {
			t.Fatalf("visible[%d].ID = %q, want %q", i, visible[i].ID, id)
		}
	}
	if len(unsupported) != 2 || unsupported[0] != protocol.HarnessDroid || unsupported[1] != protocol.HarnessOpenCode {
		t.Fatalf("unsupportedHarnesses = %v, want [droid opencode]", unsupported)
	}

	// FilterUsageQuotaEntries filtered for droid: includes explicit unsupported card!
	droidOnly, droidUnsup := client.FilterUsageQuotaEntries(merged.Entries, protocol.HarnessDroid)
	if len(droidOnly) != 1 || droidOnly[0].ID != "dr-2" || len(droidUnsup) != 0 {
		t.Fatalf("filtered droid result mismatch: visible=%+v unsup=%v", droidOnly, droidUnsup)
	}

	// FilterUsageQuotaEntries filtered for agy: shows unavailable entry explicitly!
	agyOnly, _ := client.FilterUsageQuotaEntries(merged.Entries, protocol.HarnessAntigravity)
	if len(agyOnly) != 1 || agyOnly[0].ID != "agy-1" {
		t.Fatalf("filtered agy result mismatch: %+v", agyOnly)
	}

	// FormatQuotaResetCountdown bilingual tests.
	cases := []struct {
		delta  time.Duration
		locale string
		want   string
	}{
		{3*24*time.Hour + 17*time.Hour, "zh-CN", "3天 17小时"},
		{3*24*time.Hour + 17*time.Hour, "en-US", "3d 17h"},
		{2 * 24 * time.Hour, "zh-CN", "2天"},
		{2 * 24 * time.Hour, "en-US", "2d"},
		{3*time.Hour + 51*time.Minute, "zh-CN", "3小时 51分"},
		{3*time.Hour + 51*time.Minute, "en-US", "3h 51m"},
		{3 * time.Hour, "zh-CN", "3小时"},
		{3 * time.Hour, "en-US", "3h"},
		{42 * time.Minute, "zh-CN", "42分钟"},
		{42 * time.Minute, "en-US", "42m"},
		{30 * time.Second, "zh-CN", "<1分钟"},
		{30 * time.Second, "en-US", "<1m"},
		{0, "zh-CN", ""},
		{-5 * time.Minute, "en-US", ""},
	}
	for _, tc := range cases {
		got := client.FormatQuotaResetCountdown(now.Add(tc.delta), now, tc.locale)
		if got != tc.want {
			t.Errorf("FormatQuotaResetCountdown(%v, %q) = %q, want %q", tc.delta, tc.locale, got, tc.want)
		}
	}
	if got := client.FormatQuotaResetCountdown(time.Time{}, now, "en-US"); got != "" {
		t.Errorf("FormatQuotaResetCountdown(zero) = %q, want empty", got)
	}
}
