package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopSettingsReconnectScopesLockoutToConnectingHost(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	app.hosts = []client.HostState{
		{
			Host: protocol.HostInfo{
				ID:        "host-reconn",
				Name:      "dev-reconn",
				Mode:      protocol.TransportWSS,
				Address:   "wss://10.0.0.8:49280/ws",
				Connected: false,
			},
			ActiveMode: protocol.TransportWSS,
			Phase:      client.PhaseConnectingWSS,
		},
	}
	app.projects = []*projectGroup{
		{
			ID:            "proj-reconn",
			HostID:        "host-reconn",
			Name:          "AlphaRepo",
			HostCapsule:   "dev-reconn",
			RootPath:      "/repo/alpha",
			DefaultBranch: "main",
		},
	}
	app.openSettings(settingsPageGeneral)

	tt := ui.NewTester(app.View, 1380, 900)
	tt.Frame()

	// 1. Single connecting host: local preferences remain enabled while Peer Policy locks.
	if !app.isHostConnectingOrSyncing("host-reconn") {
		t.Fatal("expected host-reconn to be connecting/syncing")
	}
	if !app.isSettingsPeerPolicyLocked() || !app.isSettingsAddProjectLocked() {
		t.Fatal("expected peer policy and add project to be locked when only host is connecting")
	}
	accLang, ok := tt.AccessByRole(ui.RoleRadio, app.msgs().SettingsLangEn())
	if !ok || accLang.Disabled {
		t.Fatalf("expected local language radio enabled while reconnecting; ok=%v acc=%+v", ok, accLang)
	}
	accPeer, ok := tt.AccessByRole(ui.RoleRadio, app.msgs().SettingsPeerPolicyAskOnWake())
	if !ok || !accPeer.Disabled {
		t.Fatalf("expected peer policy radio Disabled=true when only host is connecting; ok=%v acc=%+v", ok, accPeer)
	}
	accAmbient, ok := tt.AccessByRole(ui.RoleSwitch, app.msgs().SettingsRowPeerAmbient())
	if !ok || !accAmbient.Disabled {
		t.Fatalf("expected peer ambient switch Disabled=true when only host is connecting; ok=%v acc=%+v", ok, accAmbient)
	}

	// Switch to Projects page: Add Project + connecting host's project actions are disabled.
	app.selectSettingsPage(settingsPageProjects)
	tt.Frame()

	accAdd, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SettingsProjectsAddBtn())
	if !ok || !accAdd.Disabled {
		t.Fatalf("expected Add Project button Disabled=true while only host is connecting; ok=%v acc=%+v", ok, accAdd)
	}
	accNew, ok := tt.AccessByRole(ui.RoleButton, app.msgs().SettingsProjectNewThreadBtn())
	if !ok || !accNew.Disabled {
		t.Fatalf("expected connecting host project New Thread button Disabled=true; ok=%v acc=%+v", ok, accNew)
	}

	// 2. Multi-host: add a live second host + project -> only connecting host's project stays disabled.
	app.hosts = append(app.hosts, client.HostState{
		Host: protocol.HostInfo{
			ID:        "host-live",
			Name:      "dev-live",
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
		HostCapsule:   "dev-live",
		RootPath:      "/repo/beta",
		DefaultBranch: "main",
	})
	app.notifySettings()
	tt.Frame()

	if app.isSettingsAddProjectLocked() || app.isSettingsPeerPolicyLocked() {
		t.Fatal("expected add-project and peer-policy to unlock when another host is live")
	}
	if !app.isHostConnectingOrSyncing("host-reconn") || app.isHostConnectingOrSyncing("host-live") {
		t.Fatal("expected per-host connecting state to distinguish host-reconn vs host-live")
	}

	accAdd, ok = tt.AccessByRole(ui.RoleButton, app.msgs().SettingsProjectsAddBtn())
	if !ok || accAdd.Disabled {
		t.Fatalf("expected Add Project button enabled when host-live is available; ok=%v acc=%+v", ok, accAdd)
	}

	var disabledNewCount, enabledNewCount int
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == app.msgs().SettingsProjectNewThreadBtn() {
			if a.Disabled {
				disabledNewCount++
			} else {
				enabledNewCount++
			}
		}
	}
	if disabledNewCount != 1 || enabledNewCount != 1 {
		t.Fatalf("expected exactly 1 disabled and 1 enabled project New Thread button across hosts; disabled=%d enabled=%d",
			disabledNewCount, enabledNewCount)
	}

	// 3. Usage page remains accessible while a host reconnects, and only the
	// reconnecting host's Usage filter pill is disabled.
	app.selectSettingsPage(settingsPageUsage)
	tt.Frame()

	accAllHosts, ok := tt.AccessByRole(ui.RoleRadio, app.msgs().UsageFilterAllHosts())
	if !ok || accAllHosts.Disabled {
		t.Fatalf("expected All Hosts usage filter enabled while one host is live; ok=%v acc=%+v", ok, accAllHosts)
	}
	accReconnHost, ok := tt.AccessByRole(ui.RoleRadio, "dev-reconn")
	if !ok || !accReconnHost.Disabled {
		t.Fatalf("expected reconnecting host usage filter pill Disabled=true; ok=%v acc=%+v", ok, accReconnHost)
	}
	accLiveHost, ok := tt.AccessByRole(ui.RoleRadio, "dev-live")
	if !ok || accLiveHost.Disabled {
		t.Fatalf("expected live host usage filter pill enabled; ok=%v acc=%+v", ok, accLiveHost)
	}
}
