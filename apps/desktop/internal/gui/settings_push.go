package gui

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/pkg/protocol"
)

type pendingPushStatusOutcome struct {
	hostID string
	status *protocol.PushStatusResult
	err    string
}

func (app *App) refreshPushStatusAsync(force bool) {
	if app.pool == nil {
		return
	}
	hostID, _, _, _, _ := app.resolveWorkspaceScope()
	if hostID == "" {
		hostID = app.bestPairingHostID()
	}
	if hostID == "" || !app.hasLivePoolHost(hostID) {
		return
	}
	resolvedHost := app.resolvePoolHostID(hostID)
	if !force && app.pushStatus != nil && app.pushStatusHostID == resolvedHost {
		return
	}
	if app.pushStatusLoading {
		return
	}
	app.pushStatusLoading = true
	app.pushStatusErr = ""
	app.notifySettings()

	app.bgWG.Add(1)
	go func(hid string) {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
		defer cancel()
		status, err := app.pool.GetPushStatus(ctx, hid)
		out := &pendingPushStatusOutcome{hostID: hid}
		if err != nil {
			out.err = err.Error()
		} else {
			cp := status
			out.status = &cp
		}
		app.officeMu.Lock()
		app.pendingOffice.pushStatus = out
		app.officeMu.Unlock()
		app.invalidateUI()
	}(resolvedHost)
}

func (app *App) renderSettingBlockMobilePush(_ ThemeSpec) {
	m := app.msgs()
	ui.Column().Key("settings-mobile-push-card").
		Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(Space2)).
		Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
				ui.Text(m.SettingsSecMobilePush()).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.Grow(1))
				ui.Button(m.SettingsMobilePushRefresh()).Key("btn-settings-mobile-push-refresh").
					Disabled(func() bool {
						app.settingsRev.Get()
						return app.pushStatusLoading || app.pool == nil
					}).
					KeepFocus().
					Style(s.Padding(4, 10)).
					OnClick(func() {
						app.refreshPushStatusAsync(true)
					})
			})

			ui.Dynamic(func() {
				app.settingsRev.Get()
				app.themeRev.Get()
				spec := app.currentTheme()
				curMsgs := app.msgs()

				if app.pushStatusLoading && app.pushStatus == nil {
					ui.Text(curMsgs.SettingsMobilePushChecking()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}
				if app.pushStatusErr != "" {
					ui.Text(app.pushStatusErr).Role(ui.RoleAlert).Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
					return
				}
				st := app.pushStatus
				if st == nil {
					ui.Text(curMsgs.SettingsMobilePushOffline()).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}

				latestDevErr := ""
				for _, dev := range st.Devices {
					if trimmed := strings.TrimSpace(dev.LastError); trimmed != "" {
						latestDevErr = trimmed
						break
					}
				}
				surfaceErr := strings.TrimSpace(st.DirectAPNSError)
				if surfaceErr == "" {
					surfaceErr = latestDevErr
				}

				badgeLabel := curMsgs.SettingsMobilePushUnavailable()
				badgeColor := spec.BadgeWarning
				switch {
				case surfaceErr != "":
					badgeLabel = curMsgs.SettingsMobilePushError()
					badgeColor = spec.BadgeDeletion
				case st.DirectAPNSConfigured:
					badgeLabel = curMsgs.SettingsMobilePushReadyDirect()
					badgeColor = spec.BadgeSuccess
				case st.PushSupported:
					badgeLabel = curMsgs.SettingsMobilePushReady()
					badgeColor = spec.BadgeSuccess
				}

				transport := strings.TrimSpace(st.PushTransport)
				if transport == "" {
					if st.DirectAPNSConfigured {
						transport = "direct_apns"
					} else if st.PushSupported {
						transport = "relay"
					} else {
						transport = "none"
					}
				}

				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(Space2)).Children(func() {
					ui.Text(badgeLabel).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(badgeColor))
					ui.Text(curMsgs.SettingsMobilePushSummary(st.RegisteredDevices, transport)).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Grow(1))
				})

				if !st.PushSupported {
					reasonText := ""
					switch strings.TrimSpace(st.UnsupportedReason) {
					case "apns_config_error":
						reasonText = curMsgs.SettingsMobilePushReasonApnsConfig()
					case "relay_push_unsupported":
						reasonText = curMsgs.SettingsMobilePushReasonRelayUnsupported()
					case "relay_disconnected", "":
						reasonText = curMsgs.SettingsMobilePushReasonNoTransport()
					default:
						reasonText = strings.TrimSpace(st.UnsupportedReason)
					}
					if reasonText != "" {
						ui.Text(reasonText).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					}
				}
				if surfaceErr != "" {
					ui.Text(curMsgs.SettingsMobilePushLastError(surfaceErr)).
						Role(ui.RoleAlert).
						Style(s.FontSize(12), s.TextColor(spec.BadgeDeletion))
				}
			})
		})
}
