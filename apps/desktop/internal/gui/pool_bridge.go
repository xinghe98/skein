package gui

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui/editor"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

// terminalPTYConn adapts *client.PTYConn (Resize(cols, rows uint16) error)
// to MyGo terminal.Options.Conn's expected Resize(cols, rows int) error signature.
type terminalPTYConn struct {
	*client.PTYConn
}

func (a *terminalPTYConn) Resize(cols, rows int) error {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	return a.PTYConn.Resize(uint16(min(cols, 65535)), uint16(min(rows, 65535)))
}

type securityAlertState struct {
	HostID    string
	Host      string
	ErrorCode protocol.ErrorCode
	Expected  string
	Actual    string
	Signature string
}

type mergeConflictState struct {
	ProjectID       string
	WorktreeID      string
	Branch          string
	Strategy        string
	ConflictedFiles []string
	Message         string
}

func (app *App) startLocalAutoConnect() {
	if app.pool == nil {
		return
	}
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 8*time.Second)
		defer cancel()

		hs, err := app.pool.ConnectLocal(ctx, app.homeDir, true, nil)
		if err != nil {
			app.poolMu.Lock()
			app.localConnectErr = err.Error()
			app.poolMu.Unlock()
			app.poolDirty.Store(true)
			if app.win != nil {
				app.win.Invalidate()
			}
			return
		}

		app.poolMu.Lock()
		app.localConnectErr = ""
		app.poolMu.Unlock()
		app.refreshHostWorkspace(app.bgCtx, hs.Host.ID)
	}()
}

func (app *App) refreshHostWorkspace(ctx context.Context, hostID string) {
	if app.pool == nil || strings.TrimSpace(hostID) == "" {
		return
	}
	callCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	projects, err := app.pool.ListProjects(callCtx, hostID)
	if err == nil {
		for _, proj := range projects {
			wts, wtErr := app.pool.ListWorktrees(callCtx, hostID, proj.ID)
			if wtErr == nil {
				for _, wt := range wts {
					_, _ = app.pool.DiffWorktree(callCtx, hostID, wt.ID)
				}
			}
			_, _ = app.pool.ListSessions(callCtx, hostID, proj.ID, false)
		}
	} else {
		_, _ = app.pool.ListSessions(callCtx, hostID, "", false)
	}
	_, _ = app.pool.ListApprovals(callCtx, hostID, "")
	app.poolDirty.Store(true)
	if app.win != nil {
		app.win.Invalidate()
	}
}

func (app *App) syncFromPoolIfNeeded() {
	if app.pool == nil {
		return
	}
	// Always sync when dirty or when optimistic/syncing transitions might occur.
	if app.poolDirty.Swap(false) || !app.poolEverSynced {
		app.syncFromPool()
	}
}

// SyncFromPool immediately pulls the latest snapshot from the attached *client.Pool.
func (app *App) SyncFromPool() {
	app.syncFromPool()
}

func (app *App) syncFromPool() {
	if app.pool == nil {
		return
	}
	app.poolEverSynced = true
	snap := app.pool.Snapshot()

	hostMap := make(map[string]client.HostState, len(snap.Hosts))
	for _, hs := range snap.Hosts {
		hostMap[hs.Host.ID] = hs
		if hs.Phase == client.PhaseDisconnected && hs.LastError != nil &&
			(hs.LastError.ErrorCode == protocol.ErrCertFingerprintMismatch ||
				hs.LastError.ErrorCode == protocol.ErrRelayE2EEAuthFailed) {
			alert := buildSecurityAlert(hs)
			if alert.Signature != app.dismissedSecSig {
				app.securityAlert = alert
			}
		}
	}
	app.hosts = snap.Hosts
	app.hostMap = hostMap

	// Preserve smoke workspace until live pool has projects or sessions (offline fallback).
	if len(snap.Projects) == 0 && len(snap.Sessions) == 0 {
		return
	}
	app.usingLivePool = true

	prevActiveID := app.activeThreadID
	groupsByProj := make(map[string]*projectGroup, len(snap.Projects))
	var groups []*projectGroup

	for _, proj := range snap.Projects {
		resolvedHostID := proj.HostID
		capsule := proj.HostID
		if hs, ok := lookupPoolHostState(proj.HostID, hostMap, snap.Hosts); ok {
			resolvedHostID = hs.Host.ID
			capsule = formatHostCapsule(hs)
		} else if capsule == "" {
			capsule = "local"
		}
		pg := &projectGroup{
			ID:          proj.ID,
			HostID:      resolvedHostID,
			Name:        proj.Name,
			HostCapsule: capsule,
		}
		groupsByProj[proj.ID] = pg
		groups = append(groups, pg)
	}

	// Ensure every session belongs to a project group.
	sessionList := make([]protocol.Session, 0, len(snap.Sessions))
	for _, sess := range snap.Sessions {
		sessionList = append(sessionList, sess)
	}
	sort.Slice(sessionList, func(i, j int) bool {
		if !sessionList[i].CreatedAt.Equal(sessionList[j].CreatedAt) {
			return sessionList[i].CreatedAt.After(sessionList[j].CreatedAt)
		}
		return sessionList[i].ID < sessionList[j].ID
	})

	for _, sess := range sessionList {
		pg := groupsByProj[sess.ProjectID]
		if pg == nil {
			projID := sess.ProjectID
			if projID == "" {
				projID = "proj-" + sess.HostID
			}
			resolvedHostID := sess.HostID
			capsule := sess.HostID
			if hs, ok := lookupPoolHostState(sess.HostID, hostMap, snap.Hosts); ok {
				resolvedHostID = hs.Host.ID
				capsule = formatHostCapsule(hs)
			}
			if capsule == "" {
				capsule = "local"
			}
			pg = &projectGroup{
				ID:          projID,
				HostID:      resolvedHostID,
				Name:        projID,
				HostCapsule: capsule,
			}
			groupsByProj[projID] = pg
			groups = append(groups, pg)
		}

		wtName := "main"
		branchName := "main"
		for _, wt := range snap.Worktrees[sess.ProjectID] {
			if wt.ID == sess.WorktreeID || (sess.WorktreeID == "" && wt.IsMain) {
				if wt.Name != "" {
					wtName = wt.Name
				}
				if wt.Branch != "" {
					branchName = wt.Branch
				}
				break
			}
		}

		modelLabel := sess.Model
		if modelLabel == "" {
			modelLabel = string(sess.Harness)
		}
		if modelLabel == "" {
			modelLabel = "codex"
		}

		var pendingAppr *protocol.ApprovalRequest
		if list := snap.Approvals[sess.ID]; len(list) > 0 {
			cp := list[0]
			pendingAppr = &cp
		}

		var diffPayload protocol.DiffUpdatedPayload
		if d, ok := snap.Diffs[sess.ID]; ok {
			diffPayload = d
		} else if sess.WorktreeID != "" {
			if d, ok := snap.DiffForWorktree(sess.WorktreeID); ok {
				diffPayload = d
			}
		}

		msgs := app.buildTimelineFromSnapshot(sess, snap.Timelines[sess.ID], diffPayload)
		th := &threadItem{
			ID:              sess.ID,
			ProjectID:       pg.ID,
			ProjectName:     pg.Name,
			HostID:          pg.HostID,
			HostCapsule:     pg.HostCapsule,
			WorktreeID:      sess.WorktreeID,
			WorktreeName:    wtName,
			BranchName:      branchName,
			Title:           sess.Title,
			Age:             formatRelativeAge(sess.UpdatedAt),
			Harness:         sess.Harness,
			ModelLabel:      modelLabel,
			AccessMode:      sess.AccessMode,
			Status:          sess.Status,
			Capabilities:    sess.Capabilities,
			Additions:       sess.Additions,
			Deletions:       sess.Deletions,
			RawPatch:        diffPayload.Patch,
			PendingApproval: pendingAppr,
			Messages:        msgs,
		}
		if th.Additions == 0 && diffPayload.TotalAdditions > 0 {
			th.Additions = diffPayload.TotalAdditions
		}
		if th.Deletions == 0 && diffPayload.TotalDeletions > 0 {
			th.Deletions = diffPayload.TotalDeletions
		}
		pg.Threads = append(pg.Threads, th)
	}

	sort.Slice(groups, func(i, j int) bool {
		if groups[i].HostID != groups[j].HostID {
			return groups[i].HostID < groups[j].HostID
		}
		return groups[i].ID < groups[j].ID
	})

	app.projects = groups
	app.activeThreadID = prevActiveID
	app.rebuildFlatThreads()
	if th := app.activeThread(); th != nil {
		app.activeThreadID = th.ID
		app.vim.SetActiveTarget(th.ID)
		app.syncActiveThreadPanels(th, snap)
	}
}

func (app *App) buildTimelineFromSnapshot(
	sess protocol.Session,
	tl *client.SessionTimeline,
	diff protocol.DiffUpdatedPayload,
) []*timelineMessage {
	if tl == nil {
		return nil
	}
	var out []*timelineMessage

	// Index thoughts and worklogs by turnID to attach cleanly to assistant messages.
	thoughtByTurn := make(map[string]client.ThoughtBlock, len(tl.Thoughts))
	for _, tb := range tl.Thoughts {
		if tb.TurnID != "" {
			thoughtByTurn[tb.TurnID] = tb
		}
	}
	worklogByTurn := make(map[string][]protocol.WorkLogPayload)
	for _, wl := range tl.WorkLog {
		worklogByTurn[""] = append(worklogByTurn[""], wl)
	}

	lastAssistantIdx := -1
	for _, m := range tl.Messages {
		key := m.ID
		if key == "" {
			key = fmt.Sprintf("%s-%d", sess.ID, m.Seq)
		}
		atts := make([]string, 0, len(m.Attachments)+len(m.Annotations))
		for _, a := range m.Attachments {
			if a.Path != "" {
				if a.StartLine > 0 {
					atts = append(atts, fmt.Sprintf("@%s:L%d", filepath.Base(a.Path), a.StartLine))
				} else {
					atts = append(atts, "@"+filepath.Base(a.Path))
				}
			}
		}
		for _, ann := range m.Annotations {
			atts = append(atts, fmt.Sprintf("@%s:L%d", filepath.Base(ann.FilePath), ann.Line))
		}

		tm := &timelineMessage{
			ID:          stableIntID(key),
			MsgKey:      key,
			Role:        m.Role,
			Attachments: atts,
			ThoughtOpen: app.thoughtExpanded[key],
			Content:     m.Content,
			Done:        !m.Streaming,
			Steered:     m.Steered,
		}
		if m.Role == protocol.RoleAssistant {
			if tb, ok := thoughtByTurn[m.TurnID]; ok {
				if tb.DurationMs > 0 {
					tm.ThoughtSec = fmt.Sprintf("%.1f", float64(tb.DurationMs)/1000.0)
				} else {
					tm.ThoughtSec = "0.5"
				}
				tm.ThoughtText = tb.Content
			}
			lastAssistantIdx = len(out)
		}
		out = append(out, tm)
	}

	// Attach unattached thoughts (e.g. before first message delta) or worklogs to latest assistant entry.
	if lastAssistantIdx >= 0 {
		asst := out[lastAssistantIdx]
		if len(tl.WorkLog) > 0 {
			asst.WorkLogEntries = append([]protocol.WorkLogPayload(nil), tl.WorkLog...)
			var files []string
			addSum, delSum := 0, 0
			for _, wl := range tl.WorkLog {
				for _, fp := range wl.FilePaths {
					files = append(files, filepath.Base(fp))
				}
				addSum += wl.Additions
				delSum += wl.Deletions
			}
			if len(files) > 0 {
				asst.WorkLogFiles = strings.Join(files, " & ")
			} else {
				asst.WorkLogFiles = tl.WorkLog[len(tl.WorkLog)-1].Title
			}
			asst.WorkLogAdd = addSum
			asst.WorkLogDel = delSum
		}
		if len(diff.Files) > 0 {
			asst.ShowFilesChip = true
		}
	} else if len(tl.Thoughts) > 0 {
		tb := tl.Thoughts[len(tl.Thoughts)-1]
		key := "thought-" + tb.ThoughtID
		sec := "0.5"
		if tb.DurationMs > 0 {
			sec = fmt.Sprintf("%.1f", float64(tb.DurationMs)/1000.0)
		}
		out = append(out, &timelineMessage{
			ID:          stableIntID(key),
			MsgKey:      key,
			Role:        protocol.RoleAssistant,
			ThoughtSec:  sec,
			ThoughtText: tb.Content,
			ThoughtOpen: app.thoughtExpanded[key],
			Done:        tb.Completed,
		})
	}

	// Append optimistic bubbles immediately (P1-6).
	for _, opt := range tl.Optimistic {
		key := "opt-" + opt.ClientMsgID
		out = append(out, &timelineMessage{
			ID:             stableIntID(key),
			MsgKey:         key,
			Role:           protocol.RoleUser,
			Content:        opt.Text,
			Done:           true,
			IsOptimistic:   true,
			ClientMsgID:    opt.ClientMsgID,
			DeliveryFailed: opt.DeliveryFailed,
			Steered:        opt.Kind == client.OptimisticKindTurnSteer,
		})
	}
	return out
}

func lookupPoolHostState(candidate string, hostMap map[string]client.HostState, hosts []client.HostState) (client.HostState, bool) {
	if candidate != "" {
		if hs, ok := hostMap[candidate]; ok {
			return hs, true
		}
	}
	if hs, ok := hostMap["host-local"]; ok {
		return hs, true
	}
	if len(hosts) == 1 {
		return hosts[0], true
	}
	return client.HostState{}, false
}

func (app *App) resolvePoolHostID(candidate string) string {
	if app.pool == nil {
		return candidate
	}
	if candidate != "" {
		if _, ok := app.pool.HostState(candidate); ok {
			return candidate
		}
	}
	if _, ok := app.pool.HostState("host-local"); ok {
		return "host-local"
	}
	if len(app.hosts) == 1 && app.hosts[0].Host.ID != "" {
		if _, ok := app.pool.HostState(app.hosts[0].Host.ID); ok {
			return app.hosts[0].Host.ID
		}
	}
	return candidate
}

func (app *App) syncActiveThreadPanels(th *threadItem, snap client.StateSnapshot) {
	if th == nil || !app.usingLivePool {
		return
	}
	var diffPayload protocol.DiffUpdatedPayload
	if d, ok := snap.Diffs[th.ID]; ok {
		diffPayload = d
	} else if th.WorktreeID != "" {
		if d, ok := snap.DiffForWorktree(th.WorktreeID); ok {
			diffPayload = d
		}
	}

	if diffPayload.Patch != app.lastSyncedPatch || th.ID != app.lastSyncedThreadID {
		app.lastSyncedPatch = diffPayload.Patch
		app.lastSyncedThreadID = th.ID
		app.diffFiles = append([]protocol.DiffFileStat(nil), diffPayload.Files...)
		if strings.TrimSpace(diffPayload.Patch) != "" {
			if parsed, err := editor.ParsePatch(diffPayload.Patch); err == nil {
				app.parsedPatches = parsed
			} else {
				app.parsedPatches = nil
			}
		} else {
			app.parsedPatches = nil
		}
		if app.activeFileIdx >= len(app.diffFiles) {
			app.activeFileIdx = max(0, len(app.diffFiles)-1)
		}
		if len(app.parsedPatches) > 0 {
			app.selectDiffFile(app.activeFileIdx)
		} else if app.diffState != nil {
			app.diffState.SetPatch(editor.FilePatch{})
		}
	}

	if steps, ok := snap.Plans[th.ID]; ok {
		app.planSteps = append([]protocol.PlanStep(nil), steps...)
	} else {
		app.planSteps = nil
	}
}

func (app *App) activeHostID() string {
	if th := app.activeThread(); th != nil && th.HostID != "" {
		return app.resolvePoolHostID(th.HostID)
	}
	if len(app.hosts) > 0 {
		return app.hosts[0].Host.ID
	}
	return ""
}

func (app *App) activeHostState() (client.HostState, bool) {
	hid := app.activeHostID()
	if hid == "" {
		return client.HostState{}, false
	}
	if hs, ok := app.hostMap[hid]; ok {
		return hs, true
	}
	for _, hs := range app.hosts {
		if hs.Host.ID == hid {
			return hs, true
		}
	}
	return client.HostState{}, false
}

func (app *App) isActiveHostSyncing() bool {
	if app.pool == nil {
		return false
	}
	hid := app.activeHostID()
	if hid == "" {
		return false
	}
	return app.pool.IsSyncing(hid)
}

func (app *App) hasLivePoolHost(hostID string) bool {
	if app.pool == nil {
		return false
	}
	hid := app.resolvePoolHostID(hostID)
	if hid == "" {
		return false
	}
	hs, ok := app.pool.HostState(hid)
	return ok && hs.Phase == client.PhaseLive
}

func (app *App) hostBannerStatus(hs client.HostState) string {
	m := app.msgs()
	if app.isActiveHostSyncing() || hs.Phase == client.PhaseSyncingSeq {
		return m.SyncingBadge(fmt.Sprintf("%d", hs.SyncLocalSeq), fmt.Sprintf("%d", hs.SyncTargetSeq))
	}
	if app.pool != nil && !app.usingLivePool {
		app.poolMu.Lock()
		errStr := app.localConnectErr
		app.poolMu.Unlock()
		if errStr != "" {
			return m.RemoteOfflineFallback()
		}
	}
	return ""
}

func (app *App) localizedPhase(phase client.ConnectionPhase) string {
	m := app.msgs()
	switch phase {
	case client.PhaseLive:
		return m.HostPhaseLive()
	case client.PhaseSyncingSeq:
		return m.HostPhaseSyncing()
	case client.PhaseConnectingWSS:
		return m.HostPhaseConnectingWSS()
	case client.PhaseFallbackRelay:
		return m.HostPhaseFallbackRelay()
	case client.PhaseConnectingSSH:
		return m.HostPhaseConnectingSSH()
	case client.PhaseConnectingLocal:
		return m.HostPhaseConnectingLocal()
	default:
		return m.HostPhaseDisconnected()
	}
}

func formatHostCapsule(hs client.HostState) string {
	name := hs.Host.Name
	if name == "" {
		name = hs.Host.ID
	}
	switch hs.ActiveMode {
	case protocol.TransportSSH:
		return name + "·SSH"
	case protocol.TransportWSS:
		return name + "·WSS"
	case protocol.TransportRelay:
		return name + "·Relay(E2EE)"
	default:
		if name == "local" {
			return "local"
		}
		return name
	}
}

func buildSecurityAlert(hs client.HostState) *securityAlertState {
	le := hs.LastError
	host := hs.Host.Name
	expected := hs.Host.CertFingerprintSHA256
	actual := ""
	if le != nil && le.Args != nil {
		if v := fmt.Sprint(le.Args["host"]); v != "" && v != "<nil>" {
			host = v
		}
		if v := fmt.Sprint(le.Args["expected"]); v != "" && v != "<nil>" {
			expected = v
		}
		if v := fmt.Sprint(le.Args["actual"]); v != "" && v != "<nil>" {
			actual = v
		}
	}
	if host == "" {
		host = hs.Host.Address
	}
	if host == "" {
		host = hs.Host.ID
	}
	code := protocol.ErrCertFingerprintMismatch
	if le != nil {
		code = le.ErrorCode
	}
	sig := fmt.Sprintf("%s|%s|%s|%s", hs.Host.ID, code, expected, actual)
	return &securityAlertState{
		HostID:    hs.Host.ID,
		Host:      host,
		ErrorCode: code,
		Expected:  expected,
		Actual:    actual,
		Signature: sig,
	}
}

// TriggerSecurityMismatch allows tests or transport listeners to surface the
// P1-5 High-Risk Security Blocking Modal immediately.
func (app *App) TriggerSecurityMismatch(hostID string, rpcErr *protocol.RPCError) {
	if rpcErr == nil {
		return
	}
	hs := client.HostState{
		Host: protocol.HostInfo{
			ID:   hostID,
			Name: hostID,
		},
		Phase:     client.PhaseDisconnected,
		LastError: rpcErr,
	}
	app.dismissedSecSig = ""
	app.securityAlert = buildSecurityAlert(hs)
}

func formatFingerprintGroups(fp string) string {
	trimmed := strings.TrimSpace(fp)
	if trimmed == "" {
		return "—"
	}
	prefix := ""
	rest := trimmed
	if idx := strings.IndexByte(trimmed, ':'); idx >= 0 {
		prefix = trimmed[:idx+1] + " "
		rest = trimmed[idx+1:]
	}
	var groups []string
	for i := 0; i < len(rest); i += 4 {
		end := min(i+4, len(rest))
		groups = append(groups, rest[i:end])
	}
	return prefix + strings.Join(groups, " ")
}

func stableIntID(s string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32() & 0x7fffffff)
}

func formatRelativeAge(ts time.Time) string {
	if ts.IsZero() {
		return "now"
	}
	d := time.Since(ts)
	if d < time.Minute {
		return "now"
	}
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

func (app *App) runPoolSubmitPrompt(th *threadItem, text string) {
	if app.pool == nil || th == nil {
		return
	}
	hostID := app.resolvePoolHostID(th.HostID)
	if hostID == "" {
		hostID = app.activeHostID()
	}
	isSteer := th.Status == protocol.SessionRunning && th.Capabilities.CanSteer
	sessionID := th.ID

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
		defer cancel()
		if isSteer {
			_, _ = app.pool.SteerTurn(ctx, hostID, protocol.SteerTurnParams{
				SessionID:   sessionID,
				Instruction: text,
			}, "")
		} else {
			_, _ = app.pool.StartTurn(ctx, hostID, protocol.StartTurnParams{
				SessionID: sessionID,
				Prompt:    text,
			}, "")
		}
		app.poolDirty.Store(true)
		if app.win != nil {
			app.win.Invalidate()
		}
	}()
}

func (app *App) runPoolMergeWorktree(th *threadItem, strategy, commitMsg string) {
	if app.pool == nil || th == nil {
		return
	}
	hostID := app.resolvePoolHostID(th.HostID)
	if hostID == "" {
		hostID = app.activeHostID()
	}
	params := client.MergeWorktreeParams{
		ProjectID:     th.ProjectID,
		WorktreeID:    th.WorktreeID,
		SourceBranch:  th.BranchName,
		TargetBranch:  "main",
		Strategy:      strategy,
		CommitMessage: commitMsg,
	}

	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 10*time.Second)
		defer cancel()
		err := app.pool.MergeWorktree(ctx, hostID, params)
		if err != nil {
			var rpcErr *protocol.RPCError
			if errors.As(err, &rpcErr) && rpcErr != nil && rpcErr.ErrorCode == protocol.ErrWorktreeConflict {
				files := extractStringSliceArg(rpcErr.Args, "conflicted_files")
				app.poolMu.Lock()
				app.pendingMergeResult = &mergeActionOutcome{
					Conflict: &mergeConflictState{
						ProjectID:       th.ProjectID,
						WorktreeID:      th.WorktreeID,
						Branch:          th.BranchName,
						Strategy:        strategy,
						ConflictedFiles: files,
						Message:         rpcErr.Message,
					},
				}
				app.poolMu.Unlock()
			} else {
				app.poolMu.Lock()
				app.pendingMergeResult = &mergeActionOutcome{ErrText: err.Error()}
				app.poolMu.Unlock()
			}
		} else {
			app.poolMu.Lock()
			app.pendingMergeResult = &mergeActionOutcome{
				Success:  true,
				Strategy: strategy,
				Message:  commitMsg,
			}
			app.poolMu.Unlock()
		}
		app.poolDirty.Store(true)
		if app.win != nil {
			app.win.Invalidate()
		}
	}()
}

func (app *App) applyPendingPoolMergeResult() {
	app.poolMu.Lock()
	res := app.pendingMergeResult
	app.pendingMergeResult = nil
	app.poolMu.Unlock()
	if res == nil {
		return
	}
	if res.Conflict != nil {
		app.mergeConflict = res.Conflict
		app.commitPopoverOpen = true
		return
	}
	if res.ErrText != "" {
		app.mergeErrText = res.ErrText
		app.commitPopoverOpen = true
		return
	}
	if res.Success {
		app.mergeConflict = nil
		app.mergeErrText = ""
		app.commitPopoverOpen = false
		if th := app.activeThread(); th != nil {
			app.nextMsgID++
			th.Messages = append(th.Messages, &timelineMessage{
				ID:      app.nextMsgID,
				Role:    protocol.RoleAssistant,
				Content: app.msgs().CommitAppliedMessage(res.Strategy, res.Message),
				Done:    true,
			})
		}
		app.returnToNormalFocus(vim.CtxChat)
	}
}

func extractStringSliceArg(args map[string]any, key string) []string {
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case []string:
		return append([]string(nil), v...)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := strings.TrimSpace(fmt.Sprint(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func (app *App) refreshPairedClientsAsync(hostID string) {
	hostID = app.resolvePoolHostID(hostID)
	if app.pool == nil || !app.hasLivePoolHost(hostID) {
		return
	}
	app.bgWG.Add(1)
	go func() {
		defer app.bgWG.Done()
		ctx, cancel := context.WithTimeout(app.bgCtx, 5*time.Second)
		defer cancel()
		clients, err := app.pool.ListPairedClients(ctx, hostID)
		app.poolMu.Lock()
		if err == nil {
			app.pendingPairedClients = clients
			app.hasPendingPairedClients = true
		}
		app.poolMu.Unlock()
		app.poolDirty.Store(true)
		if app.win != nil {
			app.win.Invalidate()
		}
	}()
}

func (app *App) syncPendingRemoteAsyncResults() {
	app.poolMu.Lock()
	if app.hasPendingPairedClients {
		app.pairedClients = app.pendingPairedClients
		app.hasPendingPairedClients = false
	}
	if app.hasPendingPairBundle {
		app.setActivePairingBundle(app.pendingPairBundle)
		app.pairBundleErr = app.pendingPairBundleErr
		app.hasPendingPairBundle = false
	}
	app.poolMu.Unlock()
}

type mergeActionOutcome struct {
	Success  bool
	Strategy string
	Message  string
	Conflict *mergeConflictState
	ErrText  string
}

var _ = ([]pairmodel.PairedClient)(nil)
