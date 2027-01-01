package gui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestHostBannerSyncProgressPercent(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: locale})
			defer app.Close()

			spec := app.currentTheme()
			m := app.msgs()
			wantLabel := "↻ " + m.HostPhaseSyncing()

			cases := []struct {
				name      string
				localSeq  uint64
				targetSeq uint64
			}{
				{
					name:      "84_of_112_omits_percent_and_ratio",
					localSeq:  84,
					targetSeq: 112,
				},
				{
					name:      "999_of_1000_omits_percent_and_ratio",
					localSeq:  999,
					targetSeq: 1000,
				},
				{
					name:      "1000_of_1000_omits_percent_and_ratio",
					localSeq:  1000,
					targetSeq: 1000,
				},
				{
					name:      "0_of_100_omits_percent_and_ratio",
					localSeq:  0,
					targetSeq: 100,
				},
				{
					name:      "0_of_0_omits_percent_and_ratio",
					localSeq:  0,
					targetSeq: 0,
				},
			}

			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					hs := client.HostState{
						Host: protocol.HostInfo{
							ID:   "host-wss",
							Name: "devbox",
							Mode: protocol.TransportWSS,
						},
						ActiveMode:    protocol.TransportWSS,
						Phase:         client.PhaseSyncingSeq,
						SyncLocalSeq:  tc.localSeq,
						SyncTargetSeq: tc.targetSeq,
					}

					gotStatus := app.hostBannerStatus(hs)
					if gotStatus != wantLabel {
						t.Fatalf("hostBannerStatus(%d/%d) = %q, want %q", tc.localSeq, tc.targetSeq, gotStatus, wantLabel)
					}

					gotBadge, gotColor, gotClickable := app.hostBannerBadge(spec, hs)
					if gotBadge != wantLabel {
						t.Fatalf("hostBannerBadge(%d/%d) label = %q, want %q", tc.localSeq, tc.targetSeq, gotBadge, wantLabel)
					}
					if gotColor != spec.BadgeWarning {
						t.Fatalf("hostBannerBadge(%d/%d) color = %v, want BadgeWarning %v", tc.localSeq, tc.targetSeq, gotColor, spec.BadgeWarning)
					}
					if gotClickable {
						t.Fatalf("hostBannerBadge(%d/%d) clickable = true, want false", tc.localSeq, tc.targetSeq)
					}
					if strings.Contains(gotStatus, "%") || strings.Contains(gotStatus, "/") {
						t.Fatalf("hostBannerStatus(%d/%d) = %q unexpectedly contains sync progress", tc.localSeq, tc.targetSeq, gotStatus)
					}
				})
			}
		})
	}
}

func TestSidebarHostSyncProgressPercent(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: locale})
			defer app.Close()

			app.hosts = []client.HostState{
				{
					Host: protocol.HostInfo{
						ID:        "host-wss",
						Name:      "devbox",
						Mode:      protocol.TransportWSS,
						Address:   "wss://10.0.0.8:49280/ws",
						Connected: false,
					},
					ActiveMode:    protocol.TransportWSS,
					Phase:         client.PhaseSyncingSeq,
					SyncLocalSeq:  84,
					SyncTargetSeq: 112,
				},
			}
			app.projects = []*projectGroup{
				{
					ID:            "proj-wss",
					HostID:        "host-wss",
					Name:          "AlphaRepo",
					HostCapsule:   "devbox",
					RootPath:      "/repo/alpha",
					DefaultBranch: "main",
				},
			}
			app.notifySidebar()

			tt := ui.NewTester(app.View, 1380, 900)
			tt.Frame()

			wantHeaderLabel := app.msgs().SidebarHostConnectingNamed("devbox")
			if !tt.HasText("devbox") {
				t.Fatalf("collapsed sidebar host switcher missing %q; texts=%v", "devbox", tt.Texts())
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, wantHeaderLabel); !ok {
				t.Fatalf("collapsed sidebar host switcher missing accessible label %q; all=%+v", wantHeaderLabel, tt.AccessAll())
			}
			for _, txt := range tt.Texts() {
				if strings.Contains(txt, "75%") || strings.Contains(txt, "84/112") || strings.Contains(txt, "devbox · ") {
					t.Fatalf("collapsed sidebar host switcher must not display sync progress: %q", txt)
				}
			}

			// Expand the sidebar host switcher popover and check the host row detail line.
			ensureBool(&app.sidebarHostPanelOpen).Set(true)
			app.notifySidebar()
			tt.Frame()

			wantExpandedPhase := app.localizedPhase(client.PhaseSyncingSeq)
			if !tt.HasText(wantExpandedPhase) {
				t.Fatalf("expanded sidebar host row missing %q; texts=%v", wantExpandedPhase, tt.Texts())
			}
			for _, txt := range tt.Texts() {
				if strings.Contains(txt, "75%") || strings.Contains(txt, "84/112") {
					t.Fatalf("expanded sidebar host row must not display sync progress: %q", txt)
				}
			}

			// Verify multi-host All Hosts mode stays calm on "All Hosts" even while a host syncs.
			app.hosts = append(app.hosts, client.HostState{
				Host: protocol.HostInfo{
					ID:        "host-live",
					Name:      "studio",
					Mode:      protocol.TransportWSS,
					Address:   "wss://10.0.0.9:49280/ws",
					Connected: true,
				},
				ActiveMode: protocol.TransportWSS,
				Phase:      client.PhaseLive,
			})
			app.projects = append(app.projects, &projectGroup{
				ID:            "proj-live",
				HostID:        "host-live",
				Name:          "BetaRepo",
				HostCapsule:   "studio",
				RootPath:      "/repo/beta",
				DefaultBranch: "main",
			})
			app.sidebarHostFilter = ""
			app.notifySidebar()
			tt.Frame()

			if !tt.HasText(app.msgs().SidebarHostScopeAll()) {
				t.Fatalf("all-hosts sidebar trigger must remain %q while syncing; texts=%v", app.msgs().SidebarHostScopeAll(), tt.Texts())
			}
			for _, txt := range tt.Texts() {
				if strings.Contains(txt, "75%") || strings.Contains(txt, "84/112") {
					t.Fatalf("all-hosts sidebar trigger must not display sync progress: %q", txt)
				}
			}
		})
	}
}
