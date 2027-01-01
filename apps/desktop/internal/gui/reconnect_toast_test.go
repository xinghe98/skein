package gui

import (
	"strings"
	"testing"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopReconnectFailureToastOnlyAfterFiveFailures(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: locale})
			defer app.Close()

			host := protocol.HostInfo{
				ID:      "host-drop",
				Name:    "devbox",
				Mode:    protocol.TransportWSS,
				Address: "wss://10.0.0.8:49280/ws",
			}
			rpcErr := protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrRelayUnreachable, "unreachable", nil)

			// Attempts 1..4 must produce zero toasts.
			for failures := 1; failures < client.MaxReconnectFailuresBeforeAlert; failures++ {
				app.syncReconnectFailureToasts([]client.HostState{
					{
						Host:              host,
						ActiveMode:        protocol.TransportWSS,
						Phase:             client.PhaseDisconnected,
						ReconnectFailures: failures,
						LastError:         rpcErr,
					},
				})
				if got := app.visibleToasts(); len(got) != 0 {
					t.Fatalf("failures=%d unexpectedly showed toasts: %+v", failures, got)
				}
			}

			// Failure 5 displays a single sticky DANGER toast with Retry action.
			app.syncReconnectFailureToasts([]client.HostState{
				{
					Host:              host,
					ActiveMode:        protocol.TransportWSS,
					Phase:             client.PhaseDisconnected,
					ReconnectFailures: client.MaxReconnectFailuresBeforeAlert,
					LastError:         rpcErr,
				},
			})
			toasts := app.visibleToasts()
			if len(toasts) != 1 {
				t.Fatalf("failures=%d toast count = %d, want 1", client.MaxReconnectFailuresBeforeAlert, len(toasts))
			}
			got := toasts[0]
			if got.Spec.Tone != ToastToneDanger {
				t.Fatalf("toast tone = %v, want ToastToneDanger", got.Spec.Tone)
			}
			if got.Spec.Key != hostFailedToastKey(host.ID) {
				t.Fatalf("toast key = %q, want %q", got.Spec.Key, hostFailedToastKey(host.ID))
			}
			wantTitle := app.msgs().HostConnectFailedRetriesNamed("devbox", client.MaxReconnectFailuresBeforeAlert)
			if got.Spec.Title != wantTitle {
				t.Fatalf("toast title = %q, want %q", got.Spec.Title, wantTitle)
			}
			if got.Spec.Action == nil || strings.TrimSpace(got.Spec.Action.Label) == "" {
				t.Fatalf("expected Retry action button on failure toast: %+v", got.Spec)
			}
			if got.Duration != 0 {
				t.Fatalf("expected sticky danger toast duration=0, got %v", got.Duration)
			}

			// Subsequent failures (6+) do not duplicate or replace the sticky toast.
			firstID := got.ID
			app.syncReconnectFailureToasts([]client.HostState{
				{
					Host:              host,
					ActiveMode:        protocol.TransportWSS,
					Phase:             client.PhaseDisconnected,
					ReconnectFailures: client.MaxReconnectFailuresBeforeAlert + 1,
					LastError:         rpcErr,
				},
			})
			toasts = app.visibleToasts()
			if len(toasts) != 1 || toasts[0].ID != firstID {
				t.Fatalf("failures=6 altered toast list unexpectedly: %+v", toasts)
			}

			// Recovery to PhaseLive dismisses the sticky toast automatically.
			app.syncReconnectFailureToasts([]client.HostState{
				{
					Host:              host,
					ActiveMode:        protocol.TransportWSS,
					Phase:             client.PhaseLive,
					ReconnectFailures: 0,
				},
			})
			if got := app.visibleToasts(); len(got) != 0 {
				t.Fatalf("expected recovery to PhaseLive to dismiss failure toast, got %+v", got)
			}

			// Security errors must never emit the retry-exhausted toast (security modal handles them).
			secErr := protocol.NewRPCError(protocol.CodeUnauthorized, protocol.ErrCertFingerprintMismatch, "mismatch", nil)
			app.syncReconnectFailureToasts([]client.HostState{
				{
					Host:              host,
					ActiveMode:        protocol.TransportWSS,
					Phase:             client.PhaseDisconnected,
					ReconnectFailures: client.MaxReconnectFailuresBeforeAlert,
					LastError:         secErr,
				},
			})
			if got := app.visibleToasts(); len(got) != 0 {
				t.Fatalf("security error must not emit reconnect failure toast, got %+v", got)
			}
		})
	}
}
