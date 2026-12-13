package gui

import (
	"strings"
	"sync"
	"unicode"

	"github.com/xinghe98/skein/internal/config"
)

// DesktopNotifyKind categorizes desktop OS system notification events, aligned
// with mobile system notifications and protocol.PushEventKind.
type DesktopNotifyKind string

const (
	DesktopNotifyApproval  DesktopNotifyKind = "approval"
	DesktopNotifyInput     DesktopNotifyKind = "input"
	DesktopNotifyDone      DesktopNotifyKind = "done"
	DesktopNotifyError     DesktopNotifyKind = "error"
	DesktopNotifyPeerAlert DesktopNotifyKind = "peer_alert"
)

// Valid reports whether k is a supported DesktopNotifyKind.
func (k DesktopNotifyKind) Valid() bool {
	switch k {
	case DesktopNotifyApproval, DesktopNotifyInput, DesktopNotifyDone, DesktopNotifyError, DesktopNotifyPeerAlert:
		return true
	default:
		return false
	}
}

// DesktopNotifyConfig controls OS desktop notification delivery globally and
// independently per event category.
type DesktopNotifyConfig struct {
	Enabled     bool
	OnApproval  bool
	OnInput     bool
	OnDone      bool
	OnError     bool
	OnPeerAlert bool
}

// DefaultDesktopNotifyConfig returns the default desktop notification settings
// with system notifications and all event categories enabled.
func DefaultDesktopNotifyConfig() DesktopNotifyConfig {
	return DesktopNotifyConfig{
		Enabled:     true,
		OnApproval:  true,
		OnInput:     true,
		OnDone:      true,
		OnError:     true,
		OnPeerAlert: true,
	}
}

// DesktopNotifyConfigFromAppConfig projects NotificationsConfig from config.toml
// into DesktopNotifyConfig.
func DesktopNotifyConfigFromAppConfig(cfg config.NotificationsConfig) DesktopNotifyConfig {
	return DesktopNotifyConfig{
		Enabled:     cfg.DesktopEnabled,
		OnApproval:  cfg.NotifyOnApproval,
		OnInput:     cfg.NotifyOnInput,
		OnDone:      cfg.NotifyOnDone,
		OnError:     cfg.NotifyOnError,
		OnPeerAlert: cfg.NotifyOnPeerAlert,
	}
}

// DesktopNotification describes one sanitized desktop system notification event.
type DesktopNotification struct {
	Kind      DesktopNotifyKind
	Title     string
	Body      string
	SessionID string
	HostID    string
	Boundary  string
}

const (
	maxRecentNotifications = 64
	maxNotifyTitleRunes    = 120
	maxNotifyBodyRunes     = 240
)

// DesktopNotifier dispatches OS-native desktop system notifications asynchronously.
// In headless mode, it never invokes OS notification commands or APIs and records
// emitted notifications in a bounded 64-entry history for deterministic tests.
type DesktopNotifier struct {
	mu       sync.Mutex
	cfg      DesktopNotifyConfig
	headless bool
	recent   []DesktopNotification
}

// NewDesktopNotifier constructs a DesktopNotifier with the given configuration
// and headless mode.
func NewDesktopNotifier(cfg DesktopNotifyConfig, headless bool) *DesktopNotifier {
	return &DesktopNotifier{
		cfg:      cfg,
		headless: headless,
	}
}

// SetConfig updates the notifier's DesktopNotifyConfig safely.
func (n *DesktopNotifier) SetConfig(cfg DesktopNotifyConfig) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.cfg = cfg
	n.mu.Unlock()
}

// Config returns the current DesktopNotifyConfig snapshot.
func (n *DesktopNotifier) Config() DesktopNotifyConfig {
	if n == nil {
		return DesktopNotifyConfig{}
	}
	n.mu.Lock()
	cfg := n.cfg
	n.mu.Unlock()
	return cfg
}

// SetHeadless switches headless recording mode on or off.
func (n *DesktopNotifier) SetHeadless(headless bool) {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.headless = headless
	n.mu.Unlock()
}

// IsHeadless reports whether the notifier is currently in headless mode.
func (n *DesktopNotifier) IsHeadless() bool {
	if n == nil {
		return true
	}
	n.mu.Lock()
	headless := n.headless
	n.mu.Unlock()
	return headless
}

// ShouldNotify reports whether kind is enabled under the current DesktopNotifyConfig.
func (n *DesktopNotifier) ShouldNotify(kind DesktopNotifyKind) bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	cfg := n.cfg
	n.mu.Unlock()
	return desktopNotifyEnabled(cfg, kind)
}

func desktopNotifyEnabled(cfg DesktopNotifyConfig, kind DesktopNotifyKind) bool {
	if !cfg.Enabled {
		return false
	}
	switch kind {
	case DesktopNotifyApproval:
		return cfg.OnApproval
	case DesktopNotifyInput:
		return cfg.OnInput
	case DesktopNotifyDone:
		return cfg.OnDone
	case DesktopNotifyError:
		return cfg.OnError
	case DesktopNotifyPeerAlert:
		return cfg.OnPeerAlert
	default:
		return false
	}
}

// Notify dispatches a sanitized desktop notification if enabled by DesktopNotifyConfig.
// Dispatch is always non-blocking; in headless mode, Notify only records the event
// in RecentNotifications() without invoking OS commands or APIs.
func (n *DesktopNotifier) Notify(notif DesktopNotification) {
	if n == nil || !notif.Kind.Valid() {
		return
	}

	sanitized, ok := sanitizeDesktopNotification(notif)
	if !ok {
		return
	}

	n.mu.Lock()
	if !desktopNotifyEnabled(n.cfg, sanitized.Kind) {
		n.mu.Unlock()
		return
	}
	if len(n.recent) >= maxRecentNotifications {
		copy(n.recent, n.recent[1:])
		n.recent[len(n.recent)-1] = sanitized
	} else {
		n.recent = append(n.recent, sanitized)
	}
	headless := n.headless
	n.mu.Unlock()

	if headless {
		return
	}
	dispatchPlatformNotification(sanitized)
}

// RecentNotifications returns a copy of the bounded notification history (up to 64 entries).
func (n *DesktopNotifier) RecentNotifications() []DesktopNotification {
	if n == nil {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.recent) == 0 {
		return nil
	}
	out := make([]DesktopNotification, len(n.recent))
	copy(out, n.recent)
	return out
}

// ClearRecentNotifications clears the recorded notification history.
func (n *DesktopNotifier) ClearRecentNotifications() {
	if n == nil {
		return
	}
	n.mu.Lock()
	n.recent = nil
	n.mu.Unlock()
}

func sanitizeDesktopNotification(in DesktopNotification) (DesktopNotification, bool) {
	title := sanitizeNotificationText(in.Title, maxNotifyTitleRunes)
	body := sanitizeNotificationText(in.Body, maxNotifyBodyRunes)
	if title == "" && body == "" {
		return DesktopNotification{}, false
	}
	if title == "" {
		title = "Skein"
	}
	return DesktopNotification{
		Kind:      in.Kind,
		Title:     title,
		Body:      body,
		SessionID: strings.TrimSpace(in.SessionID),
		HostID:    strings.TrimSpace(in.HostID),
		Boundary:  strings.TrimSpace(in.Boundary),
	}, true
}

func sanitizeNotificationText(raw string, maxRunes int) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var cleaned strings.Builder
	cleaned.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			cleaned.WriteByte(' ')
		case unicode.IsControl(r):
			continue
		default:
			cleaned.WriteRune(r)
		}
	}
	fields := strings.Fields(cleaned.String())
	if len(fields) == 0 {
		return ""
	}
	text := strings.Join(fields, " ")
	if maxRunes <= 0 {
		return text
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	if maxRunes == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}
