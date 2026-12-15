package daemon

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultMentionTokenCap = 450
	minAutoMentionTokenCap = 300
	maxAutoMentionTokenCap = 600
	minMentionTokenCap     = 128
	maxMentionTokenCap     = 1200

	maxMentionTouchedFiles = 12
	maxMentionClaimedPaths = 8
)

// SessionMentionResolver resolves explicit @session ContextAttachments into
// bounded, policy-compliant XML context for the harness turn copy without
// polluting persisted timeline events.
type SessionMentionResolver interface {
	ResolveSessionMention(ctx context.Context, callerSessionID, projectID, targetSessionID string, tokenCap int) string
}

// RoleMentionResolver resolves explicit @role ContextAttachments in compound prompts
// into compact, policy-compliant <skein_mentioned_role> XML instructions for the harness
// turn copy without polluting persisted timeline events.
type RoleMentionResolver interface {
	ResolveRoleMention(ctx context.Context, callerSessionID, projectID, roleSlug string) string
}

var (
	_ SessionMentionResolver = (*PeerCoordinator)(nil)
	_ RoleMentionResolver    = (*PeerCoordinator)(nil)
)

// ResolveRoleMention builds a compact, sanitized <skein_mentioned_role> XML block
// for roleSlug within projectID, respecting the project's effective PeerPolicy and
// live role catalog resolution.
func (c *PeerCoordinator) ResolveRoleMention(
	ctx context.Context,
	_ string,
	projectID string,
	roleSlug string,
) string {
	if c == nil {
		return ""
	}
	canonName := protocol.CanonicalRoleName(roleSlug)
	if canonName == "" {
		return ""
	}
	safeName := sanitizeXMLAttr(canonName)
	projectID = strings.TrimSpace(projectID)

	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		policy = c.defaultPolicy
	}
	if policy.Policy == protocol.PeerPolicyOff || policy.Policy == protocol.PeerPolicyAmbientRead {
		safePol := sanitizeXMLAttr(string(policy.Policy))
		return fmt.Sprintf(
			`<skein_mentioned_role name=%q policy=%q delegatable="false">Subagent delegation is disabled under project peer policy (%s); handle this request directly without spawning a role subagent.</skein_mentioned_role>`,
			safeName,
			safePol,
			safePol,
		)
	}

	if c.roleMgr == nil {
		return fmt.Sprintf(
			`<skein_mentioned_role name=%q available="false" reason="unavailable">Model role @%s is currently unavailable; handle this directly or inform the user.</skein_mentioned_role>`,
			safeName,
			safeName,
		)
	}

	roles, err := c.roleMgr.ListResolvedRoles(ctx, false)
	if err != nil {
		return fmt.Sprintf(
			`<skein_mentioned_role name=%q available="false" reason="unavailable">Model role @%s could not be resolved right now; handle this directly or inform the user.</skein_mentioned_role>`,
			safeName,
			safeName,
		)
	}

	var matched *protocol.ResolvedModelRole
	for i := range roles {
		if protocol.CanonicalRoleName(roles[i].Name) == canonName {
			matched = &roles[i]
			break
		}
	}
	if matched == nil {
		return fmt.Sprintf(
			`<skein_mentioned_role name=%q available="false" reason="not_found">Model role @%s is not configured; handle this directly or inform the user.</skein_mentioned_role>`,
			safeName,
			safeName,
		)
	}
	if !matched.Configured || !matched.Available {
		reason := strings.TrimSpace(matched.UnavailableReason)
		if reason == "" {
			if !matched.Configured {
				reason = RoleUnavailableNotConfigured
			} else {
				reason = "unavailable"
			}
		}
		safeReason := sanitizeXMLAttr(reason)
		return fmt.Sprintf(
			`<skein_mentioned_role name=%q available="false" reason=%q>Model role @%s is currently unavailable (%s); handle this directly or inform the user.</skein_mentioned_role>`,
			safeName,
			safeReason,
			safeName,
			safeReason,
		)
	}

	target := matched.EffectiveTarget.Normalized()
	attrs := []string{
		fmt.Sprintf("name=%q", safeName),
		fmt.Sprintf("harness=%q", sanitizeXMLAttr(string(target.Harness))),
	}
	if target.Model != "" {
		attrs = append(attrs, fmt.Sprintf("model=%q", sanitizeXMLAttr(target.Model)))
	}
	if target.Effort != "" {
		attrs = append(attrs, fmt.Sprintf("effort=%q", sanitizeXMLAttr(target.Effort)))
	}
	if matched.AccessMode != "" {
		attrs = append(attrs, fmt.Sprintf("access_mode=%q", sanitizeXMLAttr(string(matched.AccessMode))))
	}
	attrs = append(attrs, fmt.Sprintf("ephemeral=%q", strconv.FormatBool(matched.Ephemeral)))

	var b strings.Builder
	b.WriteString("<skein_mentioned_role ")
	b.WriteString(strings.Join(attrs, " "))
	b.WriteString(">\n")
	if when := compactHandoffText(matched.When, protocol.MaxRoleWhenRunes); when != "" {
		b.WriteString("<when>")
		b.WriteString(escapeRoleMentionTagBreakout(when))
		b.WriteString("</when>\n")
	}
	_, _ = fmt.Fprintf(
		&b,
		"<dispatch>The user explicitly invoked @%s. Delegate the requested subtask(s) via skeind peer spawn --role %s --prompt \"<self-contained task>\" --wait.</dispatch>\n",
		safeName,
		safeName,
	)
	b.WriteString("</skein_mentioned_role>")
	return b.String()
}

func escapeRoleMentionTagBreakout(s string) string {
	if s == "" {
		return ""
	}
	return strings.ReplaceAll(s, "</skein_mentioned_role>", `<\/skein_mentioned_role>`)
}

// ResolveSessionMention builds a sanitized, token-bounded <skein_mentioned_session> XML
// snapshot for targetSessionID strictly within projectID, respecting the project's
// effective PeerPolicy and never leaking cross-project session details.
func (c *PeerCoordinator) ResolveSessionMention(
	ctx context.Context,
	callerSessionID string,
	projectID string,
	targetSessionID string,
	tokenCap int,
) string {
	if c == nil || c.store == nil {
		return ""
	}
	callerSessionID = strings.TrimSpace(callerSessionID)
	projectID = strings.TrimSpace(projectID)
	targetSessionID = strings.TrimSpace(targetSessionID)
	if projectID == "" || targetSessionID == "" {
		return ""
	}

	if c.presence != nil {
		c.presence.Sync(ctx)
	}

	targetSess, err := c.store.GetSession(ctx, targetSessionID)
	if err != nil {
		return ""
	}
	// Strict same-project security isolation: NEVER leak cross-project session info.
	if strings.TrimSpace(targetSess.ProjectID) != projectID {
		return ""
	}

	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		policy = c.defaultPolicy
	}

	var pres protocol.PeerPresence
	hasPres := false
	if c.presence != nil {
		pres, hasPres = c.presence.GetSessionPresence(targetSess.ID)
	}

	title := sanitizeXMLAttr(targetSess.Title)
	if title == "" && hasPres {
		title = sanitizeXMLAttr(pres.Title)
	}
	if title == "" {
		title = sanitizeXMLAttr(targetSess.ID)
	}

	safeID := sanitizeXMLAttr(targetSess.ID)
	if policy.Policy == protocol.PeerPolicyOff {
		return fmt.Sprintf(
			`<skein_mentioned_session id=%q title=%q policy="off">Peer collaboration is disabled by project policy; sibling session context is isolated.</skein_mentioned_session>`,
			safeID,
			title,
		)
	}

	harness := targetSess.Harness
	if harness == "" && hasPres {
		harness = pres.Harness
	}
	model := strings.TrimSpace(targetSess.Model)
	if model == "" && hasPres {
		model = strings.TrimSpace(pres.Model)
	}

	status := targetSess.Status
	if hasPres && pres.Status != "" {
		status = pres.Status
	}
	if status == "" {
		status = protocol.SessionIdle
	}

	var targetWTPath string
	branch := ""
	if hasPres {
		branch = strings.TrimSpace(pres.Branch)
		targetWTPath = strings.TrimSpace(pres.WorktreePath)
	}
	if targetSess.WorktreeID != "" && (branch == "" || targetWTPath == "") {
		if wt, wtErr := c.store.GetWorktree(ctx, targetSess.WorktreeID); wtErr == nil {
			if branch == "" {
				branch = strings.TrimSpace(wt.Branch)
			}
			if targetWTPath == "" {
				targetWTPath = strings.TrimSpace(wt.Path)
			}
		}
	}
	if targetSess.SourceContext != nil {
		if branch == "" {
			branch = strings.TrimSpace(targetSess.SourceContext.Branch)
		}
		if targetWTPath == "" {
			targetWTPath = strings.TrimSpace(targetSess.SourceContext.WorktreePath)
		}
	}

	activeTool := ""
	currentIntent := ""
	var touchedFiles []string
	var claimedPaths []string
	if hasPres {
		activeTool = compactHandoffText(pres.ActiveTool, 64)
		currentIntent = compactHandoffText(pres.CurrentIntent, 160)
		for _, f := range pres.TouchedFiles {
			if clean := compactHandoffText(f, 140); clean != "" {
				touchedFiles = appendUniqueSorted(touchedFiles, clean)
			}
		}
		for _, cp := range pres.ClaimedPaths {
			if clean := compactHandoffText(cp, 140); clean != "" {
				claimedPaths = appendUniqueSorted(claimedPaths, clean)
			}
		}
	}

	sameWorktree := c.sessionsShareWorktree(ctx, callerSessionID, targetSess, targetWTPath)

	effectiveCap := resolveSessionMentionTokenCap(tokenCap, policy.TokenCap)

	packet, handoffErr := BuildContextHandoff(ctx, c.store, HandoffBuildOptions{
		SourceSessionID: targetSess.ID,
		SourceHarness:   harness,
		TargetHarness:   harness,
		Mode:            HandoffModeFull,
		TokenCap:        effectiveCap,
	})
	var digestText string
	if handoffErr == nil {
		for _, f := range packet.ChangedFiles {
			if clean := compactHandoffText(f, 140); clean != "" {
				touchedFiles = appendUniqueSorted(touchedFiles, clean)
			}
		}
		if currentIntent == "" && strings.TrimSpace(packet.OriginalRequest) != "" {
			currentIntent = compactHandoffText(packet.OriginalRequest, 160)
		}
		digestText = extractMentionDigestBody(packet.PromptText)
	}
	if digestText == "" {
		if d, dErr := c.store.GetSessionDigest(ctx, targetSess.ID); dErr == nil {
			if summary := strings.TrimSpace(sanitizeHandoffText(d.Summary)); summary != "" {
				digestText = compactHandoffText(summary, 240)
				if currentIntent == "" {
					currentIntent = compactHandoffText(summary, 160)
				}
			}
		}
	}

	return renderMentionedSessionXML(mentionedSessionRenderInput{
		SessionID:     safeID,
		Title:         title,
		Harness:       sanitizeXMLAttr(string(harness)),
		Model:         sanitizeXMLAttr(model),
		Branch:        sanitizeXMLAttr(branch),
		Status:        sanitizeXMLAttr(string(status)),
		ActiveTool:    sanitizeXMLAttr(activeTool),
		SameWorktree:  sameWorktree,
		Policy:        policy.Policy,
		CurrentIntent: currentIntent,
		TouchedFiles:  touchedFiles,
		ClaimedPaths:  claimedPaths,
		DigestText:    digestText,
		TokenCap:      effectiveCap,
	})
}

func (c *PeerCoordinator) sessionsShareWorktree(
	ctx context.Context,
	callerSessionID string,
	targetSess protocol.Session,
	targetWTPath string,
) bool {
	if callerSessionID == "" {
		return false
	}
	var callerWTID, callerWTPath string
	if c.presence != nil {
		if callerPres, ok := c.presence.GetSessionPresence(callerSessionID); ok {
			callerWTID = strings.TrimSpace(callerPres.WorktreeID)
			callerWTPath = strings.TrimSpace(callerPres.WorktreePath)
		}
	}
	if callerWTID == "" && callerWTPath == "" && c.store != nil {
		if callerSess, err := c.store.GetSession(ctx, callerSessionID); err == nil {
			callerWTID = strings.TrimSpace(callerSess.WorktreeID)
			if callerSess.SourceContext != nil {
				callerWTPath = strings.TrimSpace(callerSess.SourceContext.WorktreePath)
			}
			if callerWTPath == "" && callerWTID != "" {
				if wt, wtErr := c.store.GetWorktree(ctx, callerWTID); wtErr == nil {
					callerWTPath = strings.TrimSpace(wt.Path)
				}
			}
		}
	}

	targetWTID := strings.TrimSpace(targetSess.WorktreeID)
	if callerWTID != "" && targetWTID != "" {
		return callerWTID == targetWTID
	}
	if callerWTPath != "" && targetWTPath != "" {
		return normalizeComparePath(callerWTPath) == normalizeComparePath(targetWTPath)
	}
	return false
}

func resolveSessionMentionTokenCap(requestedCap, policyCap int) int {
	if requestedCap > 0 {
		if requestedCap < minMentionTokenCap {
			return minMentionTokenCap
		}
		if requestedCap > maxMentionTokenCap {
			return maxMentionTokenCap
		}
		return requestedCap
	}
	if policyCap <= 0 {
		return defaultMentionTokenCap
	}
	if policyCap < minAutoMentionTokenCap {
		return minAutoMentionTokenCap
	}
	if policyCap > maxAutoMentionTokenCap {
		return maxAutoMentionTokenCap
	}
	return policyCap
}

func extractMentionDigestBody(promptText string) string {
	trimmed := strings.TrimSpace(sanitizeHandoffText(promptText))
	if trimmed == "" {
		return ""
	}
	// Strip outer <portable_context_handoff ...> wrapper when present so the tight
	// @session mention token budget goes toward actual request/plan/history content.
	if strings.HasPrefix(trimmed, "<portable_context_handoff") {
		if nl := strings.IndexByte(trimmed, '\n'); nl >= 0 {
			trimmed = trimmed[nl+1:]
		}
		trimmed = strings.TrimSuffix(strings.TrimSpace(trimmed), "</portable_context_handoff>")
		trimmed = strings.TrimSpace(trimmed)
	}
	return escapeMentionTagBreakout(trimmed)
}

func escapeMentionTagBreakout(s string) string {
	if s == "" {
		return ""
	}
	return strings.ReplaceAll(s, "</skein_mentioned_session>", "<\\/skein_mentioned_session>")
}

type mentionedSessionRenderInput struct {
	SessionID     string
	Title         string
	Harness       string
	Model         string
	Branch        string
	Status        string
	ActiveTool    string
	SameWorktree  bool
	Policy        protocol.PeerPolicyMode
	CurrentIntent string
	TouchedFiles  []string
	ClaimedPaths  []string
	DigestText    string
	TokenCap      int
}

func renderMentionedSessionXML(in mentionedSessionRenderInput) string {
	maxBytes := in.TokenCap * 4
	if maxBytes < minMentionTokenCap*4 {
		maxBytes = minMentionTokenCap * 4
	}

	attrs := []string{
		fmt.Sprintf("id=%q", in.SessionID),
		fmt.Sprintf("title=%q", in.Title),
	}
	if in.Harness != "" {
		attrs = append(attrs, fmt.Sprintf("harness=%q", in.Harness))
	}
	if in.Model != "" {
		attrs = append(attrs, fmt.Sprintf("model=%q", in.Model))
	}
	if in.Branch != "" {
		attrs = append(attrs, fmt.Sprintf("branch=%q", in.Branch))
	}
	if in.Status != "" {
		attrs = append(attrs, fmt.Sprintf("status=%q", in.Status))
	}
	if in.ActiveTool != "" {
		attrs = append(attrs, fmt.Sprintf("tool=%q", in.ActiveTool))
	}
	if in.SameWorktree {
		attrs = append(attrs, `same_worktree="true"`)
	}
	if in.Policy != "" {
		attrs = append(attrs, fmt.Sprintf("policy=%q", sanitizeXMLAttr(string(in.Policy))))
	}

	openTag := "<skein_mentioned_session " + strings.Join(attrs, " ") + ">\n"
	closeTag := "</skein_mentioned_session>"

	var hint string
	switch in.Policy {
	case protocol.PeerPolicyAskOnWake, protocol.PeerPolicyAutoCollaborate:
		if protocol.SessionStatus(in.Status).IsWorking() {
			hint = fmt.Sprintf(
				"Coordinate with this working sibling session using `skeind peer read %s`, `skeind peer diff %s`, `skeind peer send --to %s \"<msg>\" --wake`, or `skeind peer ask --to %s \"<msg>\"`.",
				in.SessionID, in.SessionID, in.SessionID, in.SessionID,
			)
		} else {
			statusLabel := strings.TrimSpace(in.Status)
			if statusLabel == "" {
				statusLabel = string(protocol.SessionIdle)
			}
			hint = fmt.Sprintf(
				"This sibling session is not working (status=%s) and is read-only; inspect it with `skeind peer read %s` or `skeind peer diff %s` without messaging or waking it.",
				statusLabel, in.SessionID, in.SessionID,
			)
		}
	default:
		hint = fmt.Sprintf(
			"Inspect this sibling session with `skeind peer read %s` or `skeind peer diff %s` (read-only under ambient_read policy).",
			in.SessionID, in.SessionID,
		)
	}
	hintBlock := fmt.Sprintf("<collaboration_hint>%s</collaboration_hint>\n", hint)

	bodyBudget := maxBytes - len(openTag) - len(hintBlock) - len(closeTag)
	if bodyBudget < 0 {
		bodyBudget = 0
	}

	var body strings.Builder
	remaining := bodyBudget

	// 1. Current intent
	if intent := escapeMentionTagBreakout(strings.TrimSpace(in.CurrentIntent)); intent != "" && remaining > 24 {
		const intentOpen = "<intent>"
		const intentClose = "</intent>\n"
		avail := remaining - len(intentOpen) - len(intentClose)
		if avail > 12 {
			line := intentOpen + truncateUTF8Bytes(intent, avail) + intentClose
			body.WriteString(line)
			remaining -= len(line)
		}
	}

	// 2. Touched files (bounded list)
	if len(in.TouchedFiles) > 0 && remaining > 48 {
		filesBudget := remaining
		if in.DigestText != "" || len(in.ClaimedPaths) > 0 {
			capped := max(160, (bodyBudget*30)/100)
			if capped < filesBudget {
				filesBudget = capped
			}
		}
		if sec := renderBoundedMentionList("touched_files", in.TouchedFiles, maxMentionTouchedFiles, filesBudget); sec != "" {
			body.WriteString(sec)
			remaining -= len(sec)
		}
	}

	// 3. Claimed paths (bounded list)
	if len(in.ClaimedPaths) > 0 && remaining > 48 {
		claimsBudget := remaining
		if in.DigestText != "" {
			capped := max(120, (bodyBudget*20)/100)
			if capped < claimsBudget {
				claimsBudget = capped
			}
		}
		if sec := renderBoundedMentionList("claimed_paths", in.ClaimedPaths, maxMentionClaimedPaths, claimsBudget); sec != "" {
			body.WriteString(sec)
			remaining -= len(sec)
		}
	}

	// 4. Compact sanitized digest
	if digest := strings.TrimSpace(in.DigestText); digest != "" && remaining > 32 {
		const digestOpen = "<digest>\n"
		const digestClose = "\n</digest>\n"
		avail := remaining - len(digestOpen) - len(digestClose)
		if avail > 16 {
			clipped := truncateUTF8Bytes(digest, avail)
			if clipped != "" {
				sec := digestOpen + clipped + digestClose
				body.WriteString(sec)
				remaining -= len(sec)
			}
		}
	}

	out := openTag + body.String() + hintBlock + closeTag
	if len(out) > maxBytes {
		innerMax := maxBytes - len(openTag) - len(closeTag) - 1
		if innerMax <= 0 {
			return openTag + closeTag
		}
		inner := body.String() + hintBlock
		out = openTag + truncateUTF8Bytes(inner, innerMax) + "\n" + closeTag
	}
	return out
}

func renderBoundedMentionList(tag string, items []string, maxItems, budget int) string {
	if len(items) == 0 || budget <= 0 {
		return ""
	}
	cleanItems := slices.Clone(items)
	header := fmt.Sprintf("<%s count=\"%d\">\n", tag, len(cleanItems))
	footer := fmt.Sprintf("</%s>\n", tag)
	if len(header)+len(footer) >= budget {
		return ""
	}

	var b strings.Builder
	b.WriteString(header)
	avail := budget - len(header) - len(footer)
	const moreReserve = 24
	written := 0

	for i, item := range cleanItems {
		safeItem := escapeMentionTagBreakout(item)
		line := "- " + safeItem + "\n"
		moreRemaining := len(cleanItems) - i
		needReserve := 0
		if i+1 < len(cleanItems) {
			needReserve = moreReserve
		}
		if written >= maxItems || len(line)+needReserve > avail {
			if written == 0 && avail > 16 {
				trunc := "- " + truncateUTF8Bytes(safeItem, avail-3) + "\n"
				b.WriteString(trunc)
				avail -= len(trunc)
				written++
				moreRemaining = len(cleanItems) - written
			}
			if moreRemaining > 0 {
				omLine := fmt.Sprintf("- ... (+%d more)\n", moreRemaining)
				if len(omLine) <= avail {
					b.WriteString(omLine)
				}
			}
			break
		}
		b.WriteString(line)
		avail -= len(line)
		written++
	}
	if written == 0 {
		return ""
	}
	b.WriteString(footer)
	return b.String()
}
