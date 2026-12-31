package client

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	peerMessageOpenPrefix        = "<skein_peer_message"
	peerMessageCloseTag          = "</skein_peer_message>"
	subagentCompletedOpenPrefix  = "<skein_subagent_completed"
	subagentCompletedCloseTag    = "</skein_subagent_completed>"
	peerWatchTriggeredOpenPrefix = "<skein_peer_watch_triggered"
	peerWatchTriggeredCloseTag   = "</skein_peer_watch_triggered>"
	peerOverlapPrefix            = "[skein peer overlap]"

	defaultPeerSummaryMaxChars = 96
	defaultPeerPreviewMaxChars = 180
	defaultPeerReplyPreviewMax = 72
	queuedPeerPreviewMaxChars  = 140
)

// PeerDirection describes the directional relationship between a PeerMessage and
// the currently viewed session timeline.
type PeerDirection string

const (
	PeerDirectionIncoming     PeerDirection = "incoming"
	PeerDirectionOutgoing     PeerDirection = "outgoing"
	PeerDirectionBroadcastIn  PeerDirection = "broadcast_in"
	PeerDirectionBroadcastOut PeerDirection = "broadcast_out"
)

// PeerTurnTrigger captures structured provenance parsed from a peer-woken or
// peer-steered turn prompt (<skein_peer_message ...> or [skein peer overlap]).
type PeerTurnTrigger struct {
	MessageID     string                   `json:"message_id,omitempty"`
	FromSessionID string                   `json:"from_session_id,omitempty"`
	FromTitle     string                   `json:"from_title,omitempty"`
	FromHarness   protocol.HarnessKind     `json:"from_harness,omitempty"`
	FromBranch    string                   `json:"from_branch,omitempty"`
	Kind          protocol.PeerMessageKind `json:"kind,omitempty"`
	ReplyToID     string                   `json:"reply_to_id,omitempty"`
	Body          string                   `json:"body,omitempty"`
	Artifacts     []string                 `json:"artifacts,omitempty"`
	HopDepth      int                      `json:"hop_depth,omitempty"`
	Steered       bool                     `json:"steered,omitempty"`
	OverlapNotice bool                     `json:"overlap_notice,omitempty"`
}

// PeerCounterpart identifies the opposite party to display for a PeerMessage
// relative to the current session (recipient for outgoing, sender otherwise).
type PeerCounterpart struct {
	Direction PeerDirection        `json:"direction"`
	SessionID string               `json:"session_id,omitempty"`
	Title     string               `json:"title,omitempty"`
	Harness   protocol.HarnessKind `json:"harness,omitempty"`
	Branch    string               `json:"branch,omitempty"`
}

// PeerReplyContext carries compact parent-message metadata for rendering a
// reply-to reference header on a peer card.
type PeerReplyContext struct {
	MessageID       string `json:"message_id,omitempty"`
	SenderSessionID string `json:"sender_session_id,omitempty"`
	SenderTag       string `json:"sender_tag,omitempty"`
	Preview         string `json:"preview,omitempty"`
}

// PeerRepliesSummary aggregates replies to one parent peer message so the parent
// card can show a receipt strip and jump to the latest reply.
type PeerRepliesSummary struct {
	Count           int           `json:"count"`
	LatestMessageID string        `json:"latest_message_id,omitempty"`
	LatestSenderID  string        `json:"latest_sender_id,omitempty"`
	LatestSenderTag string        `json:"latest_sender_tag,omitempty"`
	LatestDirection PeerDirection `json:"latest_direction,omitempty"`
	LatestPreview   string        `json:"latest_preview,omitempty"`
}

var xmlEntityReplacer = strings.NewReplacer(
	"&quot;", `"`,
	"&apos;", "'",
	"&lt;", "<",
	"&gt;", ">",
	"&amp;", "&",
)

// ParsePeerTurnPrompt parses a peer-injected turn prompt or mid-turn steer
// instruction. It recognizes `<skein_peer_message ...>...</skein_peer_message>`,
// `<skein_subagent_completed ...>...</skein_subagent_completed>`,
// `<skein_peer_watch_triggered ...>...</skein_peer_watch_triggered>`, and
// `[skein peer overlap] <detail>` conflict-steer notices, returning (nil, false)
// for normal human prompts.
func ParsePeerTurnPrompt(content string, steered bool) (*PeerTurnTrigger, bool) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, false
	}

	if strings.HasPrefix(trimmed, peerOverlapPrefix) {
		rest := trimmed[len(peerOverlapPrefix):]
		if rest == "" || isASCIISpace(rest[0]) {
			return &PeerTurnTrigger{
				Kind:          protocol.PeerMsgAlert,
				Body:          strings.TrimSpace(rest),
				Steered:       steered,
				OverlapNotice: true,
			}, true
		}
	}

	if strings.HasPrefix(trimmed, subagentCompletedOpenPrefix) {
		return parseSubagentCompletedPrompt(trimmed, steered)
	}
	if strings.HasPrefix(trimmed, peerWatchTriggeredOpenPrefix) {
		return parsePeerWatchTriggeredPrompt(trimmed, steered)
	}

	attrs, inner, ok := parseWrappedXMLBlock(trimmed, peerMessageOpenPrefix, peerMessageCloseTag, true)
	if !ok {
		return nil, false
	}

	// Strip optional trailing <reply_hint>...</reply_hint> and extract optional
	// trailing <artifacts>...</artifacts> in either trailing order without touching
	// literal XML tags discussed inside the message body.
	body := inner
	var artifacts []string
	strippedReplyHint := false
	strippedArtifacts := false
	for !strippedReplyHint || !strippedArtifacts {
		changed := false
		if !strippedReplyHint {
			if _, rest, found := cutLastTagBlock(body, "reply_hint"); found {
				body = rest
				strippedReplyHint = true
				changed = true
			}
		}
		if !strippedArtifacts {
			if rawArtifacts, rest, found := cutLastTagBlock(body, "artifacts"); found {
				body = rest
				artifacts = parsePeerArtifactsList(rawArtifacts)
				strippedArtifacts = true
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	body = strings.TrimSpace(body)

	kind := protocol.PeerMessageKind(strings.TrimSpace(attrs["kind"]))
	if !kind.Valid() {
		kind = protocol.PeerMsgInfo
	}

	hopDepth := parseHopDepthAttr(attrs["hop_depth"])

	return &PeerTurnTrigger{
		MessageID:     strings.TrimSpace(attrs["id"]),
		FromSessionID: strings.TrimSpace(attrs["from"]),
		FromTitle:     strings.TrimSpace(attrs["from_title"]),
		FromHarness:   protocol.HarnessKind(strings.TrimSpace(attrs["from_harness"])),
		FromBranch:    strings.TrimSpace(attrs["from_branch"]),
		Kind:          kind,
		ReplyToID:     strings.TrimSpace(attrs["reply_to"]),
		Body:          body,
		Artifacts:     artifacts,
		HopDepth:      hopDepth,
		Steered:       steered,
		OverlapNotice: false,
	}, true
}

// FormatQueuedTurnPreview formats a queued follow-up prompt into a clean single-line
// preview for composer queue trays, summarizing peer/subagent/watch XML envelopes and
// conflict-steer notices without ever exposing raw `<skein_*>` XML tags.
func FormatQueuedTurnPreview(prompt string) string {
	trig, ok := ParsePeerTurnPrompt(prompt, false)
	if !ok || trig == nil {
		return strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(prompt, "\r\n", " "), "\n", " "))
	}

	summary := SummarizePeerBody(trig.Body, queuedPeerPreviewMaxChars)
	if trig.OverlapNotice {
		if summary != "" {
			return "[overlap] " + summary
		}
		return "[overlap]"
	}

	cleanHarness := protocol.HarnessKind(collapseInlineSpaces(string(trig.FromHarness)))
	cleanBranch := collapseInlineSpaces(trig.FromBranch)
	cleanTitle := collapseInlineSpaces(trig.FromTitle)
	cleanSID := collapseInlineSpaces(trig.FromSessionID)

	tag := formatCompactPeerSenderTag(cleanHarness, cleanBranch, cleanTitle, cleanSID)
	titleNotInTag := cleanHarness != "" || cleanBranch != ""

	var detail string
	if cleanTitle != "" && titleNotInTag {
		if summary != "" && summary != cleanTitle {
			detail = cleanTitle + " · " + summary
		} else {
			detail = cleanTitle
		}
	} else {
		detail = summary
	}

	switch {
	case tag != "" && detail != "":
		return tag + " " + detail
	case tag != "":
		return tag
	case detail != "":
		return detail
	default:
		if msgID := collapseInlineSpaces(trig.MessageID); msgID != "" {
			return "[" + msgID + "]"
		}
		kind := trig.Kind
		if !kind.Valid() {
			kind = protocol.PeerMsgInfo
		}
		return "[" + string(kind) + "]"
	}
}

// IsPeerDirectionOutgoing reports whether dir represents a message authored by
// the currently viewed session (direct outgoing or broadcast outgoing).
func IsPeerDirectionOutgoing(dir PeerDirection) bool {
	return dir == PeerDirectionOutgoing || dir == PeerDirectionBroadcastOut
}

// IsPeerDirectionBroadcast reports whether dir represents a project-wide broadcast.
func IsPeerDirectionBroadcast(dir PeerDirection) bool {
	return dir == PeerDirectionBroadcastIn || dir == PeerDirectionBroadcastOut
}

// ResolvePeerDirection classifies a PeerMessage as incoming, outgoing,
// broadcast_in, or broadcast_out relative to currentSessionID.
func ResolvePeerDirection(currentSessionID string, msg protocol.PeerMessage) PeerDirection {
	cur := strings.TrimSpace(currentSessionID)
	from := strings.TrimSpace(msg.FromSessionID)
	to := strings.TrimSpace(msg.ToSessionID)

	if to == "" {
		if cur != "" && from == cur {
			return PeerDirectionBroadcastOut
		}
		return PeerDirectionBroadcastIn
	}
	if cur != "" && from == cur && to != cur {
		return PeerDirectionOutgoing
	}
	return PeerDirectionIncoming
}

// ResolvePeerCounterpart resolves the counterpart session identity (recipient for
// outgoing messages, sender otherwise), enriching missing harness/branch/title
// metadata from live presences and projected sessions.
func ResolvePeerCounterpart(
	currentSessionID string,
	msg protocol.PeerMessage,
	presences map[string]protocol.PeerPresence,
	sessions map[string]protocol.Session,
) PeerCounterpart {
	dir := ResolvePeerDirection(currentSessionID, msg)
	if dir == PeerDirectionOutgoing {
		sid, title, harness, branch := enrichPeerParticipant(
			msg.ToSessionID,
			msg.ToTitle,
			msg.ToHarness,
			msg.ToBranch,
			presences,
			sessions,
		)
		return PeerCounterpart{
			Direction: dir,
			SessionID: sid,
			Title:     title,
			Harness:   harness,
			Branch:    branch,
		}
	}

	sid, title, harness, branch := enrichPeerParticipant(
		msg.FromSessionID,
		msg.FromTitle,
		msg.FromHarness,
		msg.FromBranch,
		presences,
		sessions,
	)
	return PeerCounterpart{
		Direction: dir,
		SessionID: sid,
		Title:     title,
		Harness:   harness,
		Branch:    branch,
	}
}

// SummarizePeerBody produces a single-line summary from the first non-blank line
// of body, collapsing inline whitespace and truncating rune-safely with `…` at
// maxChars (defaulting to 96 when maxChars <= 0).
func SummarizePeerBody(body string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = defaultPeerSummaryMaxChars
	}
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}

	compact := ""
	for _, line := range strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n") {
		if idx := strings.IndexByte(line, '\r'); idx >= 0 {
			line = line[:idx]
		}
		if candidate := collapseInlineSpaces(line); candidate != "" {
			compact = candidate
			break
		}
	}
	if compact == "" {
		compact = collapseInlineSpaces(trimmed)
	}
	if compact == "" {
		return ""
	}

	return truncatePeerSummary(compact, maxChars)
}

func truncatePeerSummary(compact string, maxChars int) string {
	runes := []rune(compact)
	if len(runes) <= maxChars {
		return compact
	}
	if maxChars <= 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:maxChars-1])) + "…"
}

// SummarizePeerPreview produces a compact multi-line preview for collapsed peer
// cards: blank lines are skipped, leading Markdown heading/quote markers are
// gently stripped, non-empty lines are joined with spaces, and the result is
// rune-safely truncated at maxChars (default 180 when maxChars <= 0).
func SummarizePeerPreview(body string, maxChars int) string {
	if maxChars <= 0 {
		maxChars = defaultPeerPreviewMaxChars
	}
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return ""
	}
	normalized := strings.ReplaceAll(trimmed, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	parts := make([]string, 0, 4)
	for _, rawLine := range strings.Split(normalized, "\n") {
		line := stripPeerPreviewLinePrefix(rawLine)
		if line != "" {
			parts = append(parts, line)
		}
	}
	compact := collapseInlineSpaces(strings.Join(parts, " "))
	if compact == "" {
		return ""
	}
	return truncatePeerSummary(compact, maxChars)
}

func stripPeerPreviewLinePrefix(line string) string {
	line = strings.TrimSpace(line)
	for line != "" {
		switch {
		case strings.HasPrefix(line, "> "):
			line = strings.TrimSpace(line[2:])
		case line == ">":
			return ""
		case strings.HasPrefix(line, "#"):
			i := 0
			for i < len(line) && line[i] == '#' && i < 6 {
				i++
			}
			if i > 0 && i < len(line) && (line[i] == ' ' || line[i] == '\t') {
				line = strings.TrimSpace(line[i+1:])
				continue
			}
			return collapseInlineSpaces(line)
		default:
			return collapseInlineSpaces(line)
		}
	}
	return ""
}

// IndexPeerRepliesByParentID aggregates replies by parent message ID. Each
// summary counts all replies and retains the latest reply's identity, direction,
// and multi-line preview.
func IndexPeerRepliesByParentID(
	currentSessionID string,
	allPeerMsgs []protocol.PeerMessage,
	presences map[string]protocol.PeerPresence,
	sessions map[string]protocol.Session,
) map[string]PeerRepliesSummary {
	if len(allPeerMsgs) == 0 {
		return nil
	}
	summaries := make(map[string]PeerRepliesSummary)
	latest := make(map[string]protocol.PeerMessage)
	latestIdx := make(map[string]int)
	for idx, msg := range allPeerMsgs {
		parentID := strings.TrimSpace(msg.ReplyToID)
		if parentID == "" {
			continue
		}
		summary := summaries[parentID]
		summary.Count++
		summaries[parentID] = summary
		current, hasCurrent := latest[parentID]
		if !hasCurrent || peerReplyIsNewer(msg, idx, current, latestIdx[parentID]) {
			latest[parentID] = msg
			latestIdx[parentID] = idx
		}
	}
	for parentID, reply := range latest {
		summary := summaries[parentID]
		sid, title, harness, branch := enrichPeerParticipant(
			reply.FromSessionID,
			reply.FromTitle,
			reply.FromHarness,
			reply.FromBranch,
			presences,
			sessions,
		)
		summary.LatestMessageID = strings.TrimSpace(reply.ID)
		summary.LatestSenderID = strings.TrimSpace(reply.FromSessionID)
		summary.LatestSenderTag = formatCompactPeerSenderTag(harness, branch, title, sid)
		summary.LatestDirection = ResolvePeerDirection(currentSessionID, reply)
		summary.LatestPreview = SummarizePeerPreview(reply.Body, defaultPeerPreviewMaxChars)
		summaries[parentID] = summary
	}
	return summaries
}

func peerReplyIsNewer(candidate protocol.PeerMessage, candidateIdx int, current protocol.PeerMessage, currentIdx int) bool {
	if !candidate.CreatedAt.IsZero() && !current.CreatedAt.IsZero() && !candidate.CreatedAt.Equal(current.CreatedAt) {
		return candidate.CreatedAt.After(current.CreatedAt)
	}
	if candidate.DeliveredSeq > 0 && current.DeliveredSeq > 0 && candidate.DeliveredSeq != current.DeliveredSeq {
		return candidate.DeliveredSeq > current.DeliveredSeq
	}
	return candidateIdx > currentIdx
}

// IndexPeerMessagesByID builds a lookup map from trimmed message ID to the first
// matching protocol.PeerMessage (preserving ResolvePeerReplyContext's first-match
// semantics) so resolving replies across P messages runs in O(P) instead of O(P^2).
func IndexPeerMessagesByID(allPeerMsgs []protocol.PeerMessage) map[string]protocol.PeerMessage {
	if len(allPeerMsgs) == 0 {
		return nil
	}
	byID := make(map[string]protocol.PeerMessage, len(allPeerMsgs))
	for _, candidate := range allPeerMsgs {
		if id := strings.TrimSpace(candidate.ID); id != "" {
			if _, exists := byID[id]; !exists {
				byID[id] = candidate
			}
		}
	}
	return byID
}

// ResolvePeerReplyContextWithIndex looks up msg.ReplyToID inside a prebuilt byID
// index (from IndexPeerMessagesByID) in O(1) and returns the same compact sender
// tag and single-line body preview as ResolvePeerReplyContext.
func ResolvePeerReplyContextWithIndex(
	msg protocol.PeerMessage,
	byID map[string]protocol.PeerMessage,
	presences map[string]protocol.PeerPresence,
	sessions map[string]protocol.Session,
) (PeerReplyContext, bool) {
	replyToID := strings.TrimSpace(msg.ReplyToID)
	if replyToID == "" || len(byID) == 0 {
		return PeerReplyContext{}, false
	}
	parent, found := byID[replyToID]
	if !found {
		return PeerReplyContext{}, false
	}
	return buildPeerReplyContext(replyToID, parent, presences, sessions), true
}

// ResolvePeerReplyContext looks up msg.ReplyToID inside allPeerMsgs and returns
// a compact sender tag (`[harness · branch]` or fallback title/id) plus a
// single-line body preview.
func ResolvePeerReplyContext(
	msg protocol.PeerMessage,
	allPeerMsgs []protocol.PeerMessage,
	presences map[string]protocol.PeerPresence,
	sessions map[string]protocol.Session,
) (PeerReplyContext, bool) {
	replyToID := strings.TrimSpace(msg.ReplyToID)
	if replyToID == "" || len(allPeerMsgs) == 0 {
		return PeerReplyContext{}, false
	}

	var (
		parent protocol.PeerMessage
		found  bool
	)
	for _, candidate := range allPeerMsgs {
		if strings.TrimSpace(candidate.ID) == replyToID {
			parent = candidate
			found = true
			break
		}
	}
	if !found {
		return PeerReplyContext{}, false
	}

	return buildPeerReplyContext(replyToID, parent, presences, sessions), true
}

func buildPeerReplyContext(
	replyToID string,
	parent protocol.PeerMessage,
	presences map[string]protocol.PeerPresence,
	sessions map[string]protocol.Session,
) PeerReplyContext {
	sid, title, harness, branch := enrichPeerParticipant(
		parent.FromSessionID,
		parent.FromTitle,
		parent.FromHarness,
		parent.FromBranch,
		presences,
		sessions,
	)

	return PeerReplyContext{
		MessageID:       replyToID,
		SenderSessionID: sid,
		SenderTag:       formatCompactPeerSenderTag(harness, branch, title, sid),
		Preview:         SummarizePeerBody(parent.Body, defaultPeerReplyPreviewMax),
	}
}

// SynthesizePeerMessageFromTrigger constructs a clean protocol.PeerMessage when a
// `<skein_peer_message>` or `[skein peer overlap]` turn event exists on the
// timeline without a matching EventPeerMessage entry.
func SynthesizePeerMessageFromTrigger(
	sessionID string,
	msg TimelineMessage,
	trigger *PeerTurnTrigger,
) protocol.PeerMessage {
	sid := strings.TrimSpace(sessionID)
	msgID := strings.TrimSpace(msg.ID)

	if trigger == nil {
		id := msgID
		if id == "" {
			id = fmt.Sprintf("peer-turn-%s-%d", sid, msg.Seq)
		}
		return protocol.PeerMessage{
			ID:           id,
			ToSessionID:  sid,
			Kind:         protocol.PeerMsgInfo,
			Body:         strings.TrimSpace(msg.Content),
			DeliveredSeq: msg.Seq,
			CreatedAt:    msg.Timestamp,
		}
	}

	id := strings.TrimSpace(trigger.MessageID)
	if id == "" {
		prefix := "peer-turn"
		if trigger.OverlapNotice {
			prefix = "overlap"
		}
		if msgID != "" {
			id = fmt.Sprintf("%s-%s", prefix, msgID)
		} else {
			id = fmt.Sprintf("%s-%s-%d", prefix, sid, msg.Seq)
		}
	}

	kind := trigger.Kind
	if !kind.Valid() {
		if trigger.OverlapNotice {
			kind = protocol.PeerMsgAlert
		} else {
			kind = protocol.PeerMsgInfo
		}
	}

	return protocol.PeerMessage{
		ID:            id,
		FromSessionID: strings.TrimSpace(trigger.FromSessionID),
		FromTitle:     strings.TrimSpace(trigger.FromTitle),
		FromHarness:   protocol.HarnessKind(strings.TrimSpace(string(trigger.FromHarness))),
		FromBranch:    strings.TrimSpace(trigger.FromBranch),
		ToSessionID:   sid,
		Kind:          kind,
		ReplyToID:     strings.TrimSpace(trigger.ReplyToID),
		Body:          trigger.Body,
		Artifacts:     slices.Clone(trigger.Artifacts),
		HopDepth:      trigger.HopDepth,
		DeliveredSeq:  msg.Seq,
		CreatedAt:     msg.Timestamp,
	}
}

// --- Internal helpers ---

func clonePeerTurnTrigger(t *PeerTurnTrigger) *PeerTurnTrigger {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Artifacts = slices.Clone(t.Artifacts)
	return &cp
}

func enrichTriggerFromPeerMessage(trigger *PeerTurnTrigger, pm protocol.PeerMessage) {
	if trigger == nil {
		return
	}
	if trigger.FromSessionID == "" {
		trigger.FromSessionID = strings.TrimSpace(pm.FromSessionID)
	}
	if trigger.FromTitle == "" {
		trigger.FromTitle = strings.TrimSpace(pm.FromTitle)
	}
	if trigger.FromHarness == "" {
		trigger.FromHarness = protocol.HarnessKind(strings.TrimSpace(string(pm.FromHarness)))
	}
	if trigger.FromBranch == "" {
		trigger.FromBranch = strings.TrimSpace(pm.FromBranch)
	}
	if !trigger.Kind.Valid() && pm.Kind.Valid() {
		trigger.Kind = pm.Kind
	}
	if trigger.ReplyToID == "" {
		trigger.ReplyToID = strings.TrimSpace(pm.ReplyToID)
	}
	if trigger.Body == "" {
		trigger.Body = strings.TrimSpace(pm.Body)
	}
	if len(trigger.Artifacts) == 0 && len(pm.Artifacts) > 0 {
		trigger.Artifacts = slices.Clone(pm.Artifacts)
	}
	if trigger.HopDepth == 0 && pm.HopDepth > 0 {
		trigger.HopDepth = pm.HopDepth
	}
}

func enrichPeerParticipant(
	rawSessionID string,
	rawTitle string,
	rawHarness protocol.HarnessKind,
	rawBranch string,
	presences map[string]protocol.PeerPresence,
	sessions map[string]protocol.Session,
) (sid, title string, harness protocol.HarnessKind, branch string) {
	sid = strings.TrimSpace(rawSessionID)
	title = strings.TrimSpace(rawTitle)
	harness = protocol.HarnessKind(strings.TrimSpace(string(rawHarness)))
	branch = strings.TrimSpace(rawBranch)

	if sid == "" {
		return sid, title, harness, branch
	}
	if pres, ok := presences[sid]; ok {
		if harness == "" {
			harness = protocol.HarnessKind(strings.TrimSpace(string(pres.Harness)))
		}
		if branch == "" {
			branch = strings.TrimSpace(pres.Branch)
		}
		if title == "" {
			title = strings.TrimSpace(pres.Title)
		}
	}
	if sess, ok := sessions[sid]; ok {
		if harness == "" {
			harness = protocol.HarnessKind(strings.TrimSpace(string(sess.Harness)))
		}
		if branch == "" && sess.SourceContext != nil {
			branch = strings.TrimSpace(sess.SourceContext.Branch)
		}
		if title == "" {
			title = strings.TrimSpace(sess.Title)
		}
	}
	return sid, title, harness, branch
}

func formatCompactPeerSenderTag(
	harness protocol.HarnessKind,
	branch string,
	title string,
	sessionID string,
) string {
	h := strings.TrimSpace(string(harness))
	b := strings.TrimSpace(branch)
	t := strings.TrimSpace(title)
	id := strings.TrimSpace(sessionID)
	switch {
	case h != "" && b != "":
		return fmt.Sprintf("[%s · %s]", h, b)
	case h != "":
		return fmt.Sprintf("[%s]", h)
	case b != "":
		return fmt.Sprintf("[%s]", b)
	case t != "":
		return fmt.Sprintf("[%s]", t)
	case id != "":
		return fmt.Sprintf("[%s]", id)
	default:
		return ""
	}
}

func collapseInlineSpaces(s string) string {
	fields := strings.FieldsFunc(s, unicode.IsSpace)
	if len(fields) == 0 {
		return ""
	}
	return strings.Join(fields, " ")
}

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func parseHopDepthAttr(raw string) int {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		if parsed, err := strconv.Atoi(trimmed); err == nil && parsed > 0 {
			return parsed
		}
	}
	return 0
}

type parsedInnerXMLElement struct {
	name    string
	attrs   map[string]string
	content string
}

var subagentCompletedInnerTags = map[string]bool{
	"note":          true,
	"title":         true,
	"final_reply":   true,
	"error":         true,
	"changed_files": true,
}

var peerWatchTriggeredInnerTags = map[string]bool{
	"note":          true,
	"reply":         true,
	"final_reply":   true,
	"changed_files": true,
}

func parseSubagentCompletedPrompt(trimmed string, steered bool) (*PeerTurnTrigger, bool) {
	attrs, inner, ok := parseWrappedXMLBlock(trimmed, subagentCompletedOpenPrefix, subagentCompletedCloseTag, true)
	if !ok {
		return nil, false
	}

	var (
		noteText   string
		titleText  string
		finalReply string
		errText    string
		artifacts  []string
	)
	for _, elem := range parseInnerXMLElements(inner, subagentCompletedInnerTags) {
		switch elem.name {
		case "note":
			noteText = strings.TrimSpace(elem.content)
		case "title":
			titleText = strings.TrimSpace(elem.content)
		case "final_reply":
			finalReply = strings.TrimSpace(elem.content)
		case "error":
			errText = strings.TrimSpace(elem.content)
		case "changed_files":
			artifacts = parseChangedFilesList(elem.content)
		}
	}

	childSessionID := strings.TrimSpace(attrs["child_session_id"])
	role := strings.TrimSpace(attrs["role"])
	fromTitle := titleText
	if fromTitle == "" {
		fromTitle = role
	}
	fromHarness := protocol.HarnessKind(strings.TrimSpace(attrs["harness"]))
	rawStatus := strings.TrimSpace(attrs["status"])
	statusLower := strings.ToLower(rawStatus)

	kind := protocol.PeerMsgHandoff
	if statusLower == "error" || statusLower == "cancelled" || statusLower == "canceled" || errText != "" {
		kind = protocol.PeerMsgAlert
	}

	var body string
	switch {
	case errText != "" && finalReply != "":
		body = errText + "\n\n" + finalReply
	case errText != "":
		body = errText
	default:
		body = finalReply
	}
	if noteText != "" {
		if body != "" {
			body = noteText + "\n\n" + body
		} else {
			body = noteText
		}
	}
	if body == "" {
		switch {
		case titleText != "":
			body = titleText
		case rawStatus != "":
			body = rawStatus
		default:
			body = "completed"
		}
	}

	return &PeerTurnTrigger{
		FromSessionID: childSessionID,
		FromTitle:     fromTitle,
		FromHarness:   fromHarness,
		Kind:          kind,
		Body:          body,
		Artifacts:     artifacts,
		HopDepth:      parseHopDepthAttr(attrs["hop_depth"]),
		Steered:       steered,
		OverlapNotice: false,
	}, true
}

func parsePeerWatchTriggeredPrompt(trimmed string, steered bool) (*PeerTurnTrigger, bool) {
	attrs, inner, ok := parseWrappedXMLBlock(trimmed, peerWatchTriggeredOpenPrefix, peerWatchTriggeredCloseTag, true)
	if !ok {
		return nil, false
	}

	var (
		noteText    string
		hasReplyTag bool
		replyFrom   string
		replyID     string
		replyBody   string
		finalReply  string
		artifacts   []string
	)
	for _, elem := range parseInnerXMLElements(inner, peerWatchTriggeredInnerTags) {
		switch elem.name {
		case "note":
			noteText = strings.TrimSpace(elem.content)
		case "reply":
			hasReplyTag = true
			replyFrom = strings.TrimSpace(elem.attrs["from"])
			replyID = strings.TrimSpace(elem.attrs["id"])
			replyBody = strings.TrimSpace(elem.content)
		case "final_reply":
			finalReply = strings.TrimSpace(elem.content)
		case "changed_files":
			artifacts = parseChangedFilesList(elem.content)
		}
	}

	watchID := strings.TrimSpace(attrs["watch_id"])
	target := strings.TrimSpace(attrs["target"])
	reason := strings.TrimSpace(attrs["reason"])
	reasonLower := strings.ToLower(reason)
	replyToID := strings.TrimSpace(attrs["reply_to"])

	msgID := replyID
	if msgID == "" {
		msgID = watchID
	}
	fromSessionID := replyFrom
	if fromSessionID == "" {
		fromSessionID = target
	}

	var kind protocol.PeerMessageKind
	switch {
	case hasReplyTag || reasonLower == "reply":
		kind = protocol.PeerMsgAnswer
	case reasonLower == "error" || reasonLower == "waiting_approval":
		kind = protocol.PeerMsgAlert
	case finalReply != "" || len(artifacts) > 0:
		kind = protocol.PeerMsgHandoff
	default:
		kind = protocol.PeerMsgInfo
	}

	var bodyParts []string
	if noteText != "" {
		bodyParts = append(bodyParts, noteText)
	}
	if replyBody != "" {
		bodyParts = append(bodyParts, replyBody)
	}
	if finalReply != "" && finalReply != replyBody {
		bodyParts = append(bodyParts, finalReply)
	}
	body := strings.Join(bodyParts, "\n\n")
	if body == "" && reason != "" {
		body = reason
	}

	return &PeerTurnTrigger{
		MessageID:     msgID,
		FromSessionID: fromSessionID,
		Kind:          kind,
		ReplyToID:     replyToID,
		Body:          body,
		Artifacts:     artifacts,
		HopDepth:      parseHopDepthAttr(attrs["hop_depth"]),
		Steered:       steered,
		OverlapNotice: false,
	}, true
}

func parseWrappedXMLBlock(trimmed, openPrefix, closeTag string, forbidNestedCloseTag bool) (attrs map[string]string, inner string, ok bool) {
	if !strings.HasPrefix(trimmed, openPrefix) {
		return nil, "", false
	}
	attrs, innerStart, selfClosing, ok := parseXMLOpenTagWithPrefix(trimmed, openPrefix)
	if !ok {
		return nil, "", false
	}
	if selfClosing {
		if innerStart != len(trimmed) {
			return nil, "", false
		}
		return attrs, "", true
	}
	if !strings.HasSuffix(trimmed, closeTag) {
		return nil, "", false
	}
	closeStart := len(trimmed) - len(closeTag)
	if closeStart < innerStart {
		return nil, "", false
	}
	inner = trimmed[innerStart:closeStart]
	if forbidNestedCloseTag && strings.Contains(inner, closeTag) {
		return nil, "", false
	}
	return attrs, inner, true
}

func isXMLTagNameByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func hasXMLOpenTagAfter(s, tagName string) bool {
	lower := strings.ToLower(s)
	needle := "<" + tagName
	offset := 0
	for offset < len(lower) {
		idx := strings.Index(lower[offset:], needle)
		if idx < 0 {
			return false
		}
		after := offset + idx + len(needle)
		if after < len(lower) {
			b := lower[after]
			if isASCIISpace(b) || b == '>' || (b == '/' && after+1 < len(lower) && lower[after+1] == '>') {
				return true
			}
		}
		offset = after
	}
	return false
}

func findXMLCloseTag(s, tagName string, start int) int {
	if start < 0 || start >= len(s) {
		return -1
	}
	closeMarker := "</" + tagName + ">"
	tailLower := strings.ToLower(s[start:])
	firstIdx := strings.Index(tailLower, closeMarker)
	if firstIdx < 0 {
		return -1
	}
	afterFirst := start + firstIdx + len(closeMarker)
	if !hasXMLOpenTagAfter(s[afterFirst:], tagName) {
		if lastIdx := strings.LastIndex(tailLower, closeMarker); lastIdx >= 0 {
			return start + lastIdx
		}
	}
	return start + firstIdx
}

func parseInnerXMLElements(inner string, knownTags map[string]bool) []parsedInnerXMLElement {
	if strings.TrimSpace(inner) == "" {
		return nil
	}
	out := make([]parsedInnerXMLElement, 0, 4)
	i := 0
	for i < len(inner) {
		for i < len(inner) && isASCIISpace(inner[i]) {
			i++
		}
		if i >= len(inner) {
			break
		}
		if inner[i] != '<' {
			nextLt := strings.IndexByte(inner[i:], '<')
			if nextLt < 0 {
				break
			}
			i += nextLt
		}
		nameEnd := i + 1
		for nameEnd < len(inner) && isXMLTagNameByte(inner[nameEnd]) {
			nameEnd++
		}
		rawTagName := inner[i+1 : nameEnd]
		tagName := strings.ToLower(rawTagName)
		if !knownTags[tagName] {
			i++
			continue
		}
		attrs, innerStart, selfClosing, ok := parseXMLOpenTagWithPrefix(inner[i:], "<"+rawTagName)
		if !ok {
			i++
			continue
		}
		if selfClosing {
			out = append(out, parsedInnerXMLElement{
				name:    tagName,
				attrs:   attrs,
				content: "",
			})
			i += innerStart
			continue
		}
		contentStart := i + innerStart
		closeIdx := findXMLCloseTag(inner, tagName, contentStart)
		if closeIdx < 0 {
			i = contentStart
			continue
		}
		out = append(out, parsedInnerXMLElement{
			name:    tagName,
			attrs:   attrs,
			content: inner[contentStart:closeIdx],
		})
		i = closeIdx + len("</") + len(tagName) + len(">")
	}
	return out
}

func parsePeerMessageOpenTag(s string) (attrs map[string]string, innerStart int, selfClosing bool, ok bool) {
	return parseXMLOpenTagWithPrefix(s, peerMessageOpenPrefix)
}

func parseXMLOpenTagWithPrefix(s, prefix string) (attrs map[string]string, innerStart int, selfClosing bool, ok bool) {
	if !strings.HasPrefix(s, prefix) {
		return nil, 0, false, false
	}
	i := len(prefix)
	if i >= len(s) {
		return nil, 0, false, false
	}
	// Tag name must terminate with whitespace, '>', or '/>'.
	if !isASCIISpace(s[i]) && s[i] != '>' && !(s[i] == '/' && i+1 < len(s) && s[i+1] == '>') {
		return nil, 0, false, false
	}

	attrs = make(map[string]string)
	for i < len(s) {
		for i < len(s) && isASCIISpace(s[i]) {
			i++
		}
		if i >= len(s) {
			return nil, 0, false, false
		}
		if s[i] == '>' {
			return attrs, i + 1, false, true
		}
		if s[i] == '/' && i+1 < len(s) && s[i+1] == '>' {
			return attrs, i + 2, true, true
		}

		keyStart := i
		for i < len(s) && !isASCIISpace(s[i]) && s[i] != '=' && s[i] != '>' && s[i] != '/' {
			i++
		}
		key := strings.ToLower(strings.TrimSpace(s[keyStart:i]))
		if key == "" {
			return nil, 0, false, false
		}

		for i < len(s) && isASCIISpace(s[i]) {
			i++
		}
		if i >= len(s) || s[i] != '=' {
			return nil, 0, false, false
		}
		i++ // skip '='
		for i < len(s) && isASCIISpace(s[i]) {
			i++
		}
		if i >= len(s) {
			return nil, 0, false, false
		}

		var val string
		if s[i] == '"' || s[i] == '\'' {
			quote := s[i]
			valStart := i
			i++
			closed := false
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == quote {
					closed = true
					i++
					break
				}
				i++
			}
			if !closed {
				return nil, 0, false, false
			}
			val = decodePeerAttrValue(s[valStart:i], quote)
		} else {
			valStart := i
			for i < len(s) && !isASCIISpace(s[i]) && s[i] != '>' {
				i++
			}
			val = unescapeXMLAttr(s[valStart:i])
		}
		attrs[key] = val
	}
	return nil, 0, false, false
}

func decodePeerAttrValue(rawQuoted string, quote byte) string {
	if len(rawQuoted) < 2 {
		return ""
	}
	inner := rawQuoted[1 : len(rawQuoted)-1]
	if quote == '"' && strings.ContainsRune(inner, '\\') {
		if unquoted, err := strconv.Unquote(rawQuoted); err == nil {
			return unescapeXMLAttr(unquoted)
		}
		return unescapeXMLAttr(unescapeFallbackQuoted(inner, quote))
	}
	if strings.ContainsRune(inner, '\\') {
		return unescapeXMLAttr(unescapeFallbackQuoted(inner, quote))
	}
	return unescapeXMLAttr(inner)
}

func unescapeFallbackQuoted(s string, quote byte) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			next := s[i+1]
			switch next {
			case quote, '\\':
				b.WriteByte(next)
				i++
				continue
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case 't':
				b.WriteByte('\t')
				i++
				continue
			case 'r':
				b.WriteByte('\r')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func unescapeXMLAttr(s string) string {
	if !strings.ContainsRune(s, '&') {
		return s
	}
	return xmlEntityReplacer.Replace(s)
}

func cutLastTagBlock(s, tag string) (inner, rest string, found bool) {
	trimmedRight := strings.TrimRight(s, " \t\r\n")
	closeTag := "</" + tag + ">"
	if !strings.HasSuffix(trimmedRight, closeTag) {
		return "", s, false
	}
	closeIdx := len(trimmedRight) - len(closeTag)
	openTag := "<" + tag + ">"
	openIdx := strings.LastIndex(trimmedRight[:closeIdx], openTag)
	if openIdx < 0 {
		return "", s, false
	}

	inner = trimmedRight[openIdx+len(openTag) : closeIdx]
	before := trimmedRight[:openIdx]

	// Remove a single preceding line break when the trailing tag occupied its own line.
	switch {
	case strings.HasSuffix(before, "\r\n"):
		before = before[:len(before)-2]
	case strings.HasSuffix(before, "\n"):
		before = before[:len(before)-1]
	}

	return inner, before, true
}

func parsePeerArtifactsList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseChangedFilesList(raw string) []string {
	trimmed := stripTrailingMoreCount(strings.TrimSpace(raw))
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		cleaned := stripTrailingMoreCount(strings.TrimSpace(part))
		if cleaned != "" {
			out = append(out, cleaned)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func stripTrailingMoreCount(s string) string {
	s = strings.TrimSpace(s)
	const suffix = " more)"
	if !strings.HasSuffix(s, suffix) {
		return s
	}
	if strings.HasPrefix(s, "(+") {
		digits := s[2 : len(s)-len(suffix)]
		if isAllASCIIDigits(digits) {
			return ""
		}
	}
	idx := strings.LastIndex(s, "(+")
	if idx > 0 && isASCIISpace(s[idx-1]) {
		digits := s[idx+2 : len(s)-len(suffix)]
		if isAllASCIIDigits(digits) {
			return strings.TrimSpace(s[:idx])
		}
	}
	return s
}

func isAllASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// PeerSelvedgeMark is the gutter glyph a peer card hangs on the Shuttle Column.
type PeerSelvedgeMark string

const (
	PeerMarkArrive  PeerSelvedgeMark = "arrive"
	PeerMarkDepart  PeerSelvedgeMark = "depart"
	PeerMarkSpanIn  PeerSelvedgeMark = "span_in"
	PeerMarkSpanOut PeerSelvedgeMark = "span_out"
	PeerMarkSnag    PeerSelvedgeMark = "snag"
)

// ResolvePeerSelvedgeMark maps direction, message kind, and steered flag to the
// canonical Shuttle Column gutter glyph; steered alerts render as a thread snag.
func ResolvePeerSelvedgeMark(dir PeerDirection, kind protocol.PeerMessageKind, steered bool) PeerSelvedgeMark {
	if kind == protocol.PeerMsgAlert && steered {
		return PeerMarkSnag
	}
	switch dir {
	case PeerDirectionOutgoing:
		return PeerMarkDepart
	case PeerDirectionBroadcastIn:
		return PeerMarkSpanIn
	case PeerDirectionBroadcastOut:
		return PeerMarkSpanOut
	default:
		return PeerMarkArrive
	}
}

// PeerCoupling reports whether a peer card is stitched to the assistant turn directly below it.
type PeerCoupling struct {
	Coupled bool `json:"coupled"`
	Live    bool `json:"live"`
}

// ResolvePeerCoupling couples only woke peer cards whose immediate successor is an assistant
// turn triggered by the same non-overlap peer message; Live mirrors !nextDone.
func ResolvePeerCoupling(peerMsgID string, woke, nextIsAssistant bool, nextTrigger *PeerTurnTrigger, nextDone bool) PeerCoupling {
	if !woke || !nextIsAssistant || nextTrigger == nil || nextTrigger.OverlapNotice {
		return PeerCoupling{}
	}
	cardID := strings.TrimSpace(peerMsgID)
	trigID := strings.TrimSpace(nextTrigger.MessageID)
	if cardID != "" && trigID != "" && cardID != trigID {
		return PeerCoupling{}
	}
	return PeerCoupling{
		Coupled: true,
		Live:    !nextDone,
	}
}

// PeerHopKnots returns the number of extra relay beads to draw along an arriving thread
// (0 when hopDepth < 2, capped at 2 for hopDepth >= 3).
func PeerHopKnots(hopDepth int) int {
	if hopDepth < 2 {
		return 0
	}
	knots := hopDepth - 1
	if knots > 2 {
		return 2
	}
	return knots
}
