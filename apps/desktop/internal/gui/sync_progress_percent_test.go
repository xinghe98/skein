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

			cases := []struct {
				name       string
				localSeq   uint64
				targetSeq  uint64
				wantLabel  string
				forbidSubs []string
			}{
				{
					name:       "84_of_112_is_75pct",
					localSeq:   84,
					targetSeq:  112,
					wantLabel:  m.SyncingBadge(75),
					forbidSubs: []string{"84/112"},
				},
				{
					name:       "999_of_1000_caps_at_99pct",
					localSeq:   999,
					targetSeq:  1000,
					wantLabel:  m.SyncingBadge(99),
					forbidSubs: []string{"999/1000", "100%"},
				},
				{
					name:       "1000_of_1000_is_100pct",
					localSeq:   1000,
					targetSeq:  1000,
					wantLabel:  m.SyncingBadge(100),
					forbidSubs: []string{"1000/1000"},
				},
				{
					name:       "0_of_100_is_0pct",
					localSeq:   0,
					targetSeq:  100,
					wantLabel:  m.SyncingBadge(0),
					forbidSubs: []string{"0/100"},
				},
				{
					name:       "0_of_0_unknown_target_omits_percent_and_ratio",
					localSeq:   0,
					targetSeq:  0,
					wantLabel:  "↻ " + m.HostPhaseSyncing(),
					forbidSubs: []string{"0/0", "%"},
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
					if gotStatus != tc.wantLabel {
						t.Fatalf("hostBannerStatus(%d/%d) = %q, want %q", tc.localSeq, tc.targetSeq, gotStatus, tc.wantLabel)
					}

					gotBadge, gotColor, gotClickable := app.hostBannerBadge(spec, hs)
					if gotBadge != tc.wantLabel {
						t.Fatalf("hostBannerBadge(%d/%d) label = %q, want %q", tc.localSeq, tc.targetSeq, gotBadge, tc.wantLabel)
					}
					if gotColor != spec.BadgeWarning {
						t.Fatalf("hostBannerBadge(%d/%d) color = %v, want BadgeWarning %v", tc.localSeq, tc.targetSeq, gotColor, spec.BadgeWarning)
					}
					if gotClickable {
						t.Fatalf("hostBannerBadge(%d/%d) clickable = true, want false", tc.localSeq, tc.targetSeq)
					}
					for _, bad := range tc.forbidSubs {
						if strings.Contains(gotStatus, bad) {
							t.Fatalf("hostBannerStatus(%d/%d) = %q unexpectedly contains %q", tc.localSeq, tc.targetSeq, gotStatus, bad)
						}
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

			wantHeaderTitle := "devbox · 75%"
			wantHeaderLabel := app.msgs().SidebarHostConnectingNamed("devbox") + " · 75%"
			if !tt.HasText(wantHeaderTitle) {
				t.Fatalf("collapsed sidebar host switcher missing %q; texts=%v", wantHeaderTitle, tt.Texts())
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, wantHeaderLabel); !ok {
				t.Fatalf("collapsed sidebar host switcher missing accessible label %q; all=%+v", wantHeaderLabel, tt.AccessAll())
			}
			if tt.HasText("84/112") {
				t.Fatalf("collapsed sidebar host switcher must not display raw sequence ratio 84/112; texts=%v", tt.Texts())
			}

			// Expand the sidebar host switcher popover and check the host row detail line.
			ensureBool(&app.sidebarHostPanelOpen).Set(true)
			app.notifySidebar()
			tt.Frame()

			wantExpandedPhase := app.localizedPhase(client.PhaseSyncingSeq) + " 75%"
			if !tt.HasText(wantExpandedPhase) {
				t.Fatalf("expanded sidebar host row missing %q; texts=%v", wantExpandedPhase, tt.Texts())
			}
			if tt.HasText("84/112") {
				t.Fatalf("expanded sidebar host row must not display raw sequence ratio 84/112; texts=%v", tt.Texts())
			}

			// Verify 999/1000 caps at 99% and never renders 999/1000 or 100%.
			app.hosts[0].SyncLocalSeq = 999
			app.hosts[0].SyncTargetSeq = 1000
			app.notifySidebar()
			tt.Frame()

			wantHeaderTitle99 := "devbox · 99%"
			wantHeaderLabel99 := app.msgs().SidebarHostConnectingNamed("devbox") + " · 99%"
			wantExpanded99 := app.localizedPhase(client.PhaseSyncingSeq) + " 99%"
			if !tt.HasText(wantHeaderTitle99) || !tt.HasText(wantExpanded99) {
				t.Fatalf("sidebar missing 99%% progress (%q / %q); texts=%v", wantHeaderTitle99, wantExpanded99, tt.Texts())
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, wantHeaderLabel99); !ok {
				t.Fatalf("sidebar host switcher missing 99%% accessible label %q; all=%+v", wantHeaderLabel99, tt.AccessAll())
			}
			if tt.HasText("999/1000") || tt.HasText("100%") {
				t.Fatalf("sidebar must not display raw 999/1000 or 100%%; texts=%v", tt.Texts())
			}

			// Verify 0/0 (unknown target) omits percentage and never renders 0/0.
			app.hosts[0].SyncLocalSeq = 0
			app.hosts[0].SyncTargetSeq = 0
			app.notifySidebar()
			tt.Frame()

			wantHeaderLabelUnknown := app.msgs().SidebarHostConnectingNamed("devbox")
			if !tt.HasText("devbox") {
				t.Fatalf("collapsed sidebar host switcher missing %q when targetSeq=0; texts=%v", "devbox", tt.Texts())
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, wantHeaderLabelUnknown); !ok {
				t.Fatalf("collapsed sidebar host switcher missing accessible label %q when targetSeq=0; all=%+v", wantHeaderLabelUnknown, tt.AccessAll())
			}
			for _, txt := range tt.Texts() {
				if strings.Contains(txt, "0/0") || strings.Contains(txt, "devbox · ") || strings.Contains(txt, wantHeaderLabelUnknown+" · ") || strings.Contains(txt, app.localizedPhase(client.PhaseSyncingSeq)+" 0%") {
					t.Fatalf("sidebar rendered unexpected ratio/percent when targetSeq=0: %q", txt)
				}
			}
		})
	}
}
