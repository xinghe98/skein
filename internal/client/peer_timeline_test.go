package client_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestParsePeerTurnPrompt_FullXML(t *testing.T) {
	raw := `
<skein_peer_message id="pmsg_1" from="sess_a" from_title="Alpha Router" from_harness="codex" from_branch="feat/alpha" kind="question" reply_to="pmsg_0" hop_depth="2">
Are you modifying router.go?

Please keep the RPC error codes stable.
<artifacts>internal/daemon/router.go, pkg/protocol/entities.go</artifacts>
<reply_hint>To reply to the sender, run: skeind peer send sess_a "<your reply>" --kind answer --reply-to pmsg_1</reply_hint>
</skein_peer_message>
`
	trigger, ok := client.ParsePeerTurnPrompt(raw, false)
	if !ok || trigger == nil {
		t.Fatalf("expected peer XML prompt to parse, got ok=%v trigger=%+v", ok, trigger)
	}
	if trigger.MessageID != "pmsg_1" ||
		trigger.FromSessionID != "sess_a" ||
		trigger.FromTitle != "Alpha Router" ||
		trigger.FromHarness != protocol.HarnessCodex ||
		trigger.FromBranch != "feat/alpha" ||
		trigger.Kind != protocol.PeerMsgQuestion ||
		trigger.ReplyToID != "pmsg_0" ||
		trigger.HopDepth != 2 ||
		trigger.Steered ||
		trigger.OverlapNotice {
		t.Fatalf("unexpected parsed trigger metadata: %+v", trigger)
	}
	wantBody := "Are you modifying router.go?\n\nPlease keep the RPC error codes stable."
	if trigger.Body != wantBody {
		t.Fatalf("Body = %q, want %q", trigger.Body, wantBody)
	}
	wantArtifacts := []string{"internal/daemon/router.go", "pkg/protocol/entities.go"}
	if !slices.Equal(trigger.Artifacts, wantArtifacts) {
		t.Fatalf("Artifacts = %#v, want %#v", trigger.Artifacts, wantArtifacts)
	}

	// Verify clean JSON serialization round-trip.
	encoded, err := json.Marshal(trigger)
	if err != nil {
		t.Fatalf("json.Marshal(PeerTurnTrigger): %v", err)
	}
	var decoded client.PeerTurnTrigger
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("json.Unmarshal(PeerTurnTrigger): %v", err)
	}
	if decoded.MessageID != trigger.MessageID || decoded.FromBranch != trigger.FromBranch || !slices.Equal(decoded.Artifacts, trigger.Artifacts) {
		t.Fatalf("JSON round-trip mismatch: got %+v, want %+v", decoded, trigger)
	}
}

func TestParsePeerTurnPrompt_LegacyEscapedAndEdgeCases(t *testing.T) {
	// 1. Legacy XML lacking from_branch, from_harness, reply_to, hop_depth, <artifacts>, <reply_hint>.
	legacy := `<skein_peer_message id="pmsg_old" from="sess_legacy" from_title="Legacy Peer" kind="info">
Heads up: schema frozen.
</skein_peer_message>`
	gotLegacy, ok := client.ParsePeerTurnPrompt(legacy, true)
	if !ok || gotLegacy == nil {
		t.Fatalf("expected legacy peer XML to parse")
	}
	if gotLegacy.MessageID != "pmsg_old" ||
		gotLegacy.FromSessionID != "sess_legacy" ||
		gotLegacy.FromTitle != "Legacy Peer" ||
		gotLegacy.FromHarness != "" ||
		gotLegacy.FromBranch != "" ||
		gotLegacy.Kind != protocol.PeerMsgInfo ||
		gotLegacy.ReplyToID != "" ||
		gotLegacy.HopDepth != 0 ||
		!gotLegacy.Steered ||
		gotLegacy.OverlapNotice ||
		gotLegacy.Body != "Heads up: schema frozen." ||
		len(gotLegacy.Artifacts) != 0 {
		t.Fatalf("unexpected legacy parsed trigger: %+v", gotLegacy)
	}

	// 2. Escaped quotes, angle brackets inside quoted attributes, XML entities, and prose mentioning <artifacts>.
	tricky := `<skein_peer_message id="pmsg_esc" from="sess_x" from_title="Alpha \"Router\" > v2 &amp; Co" from_branch="feat/a&quot;b" kind="handoff">
Check the <artifacts> tag formatting in parser.
<artifacts>  a.go ,  b.go , </artifacts>
<reply_hint>To reply: skeind peer send sess_x "<your reply>" --reply-to pmsg_esc</reply_hint>
</skein_peer_message>`
	gotTricky, ok := client.ParsePeerTurnPrompt(tricky, false)
	if !ok || gotTricky == nil {
		t.Fatalf("expected tricky peer XML to parse")
	}
	if gotTricky.FromTitle != `Alpha "Router" > v2 & Co` {
		t.Fatalf("FromTitle = %q, want %q", gotTricky.FromTitle, `Alpha "Router" > v2 & Co`)
	}
	if gotTricky.FromBranch != `feat/a"b` {
		t.Fatalf("FromBranch = %q, want %q", gotTricky.FromBranch, `feat/a"b`)
	}
	if gotTricky.Body != "Check the <artifacts> tag formatting in parser." {
		t.Fatalf("Body = %q, want prose intact", gotTricky.Body)
	}
	if !slices.Equal(gotTricky.Artifacts, []string{"a.go", "b.go"}) {
		t.Fatalf("Artifacts = %#v, want [a.go b.go]", gotTricky.Artifacts)
	}

	// 3. Conflict-steer overlap notice.
	overlap := "  [skein peer overlap] internal/daemon/router.go is also touched or claimed by sess_b(Beta); coordinate before overwriting.  "
	gotOverlap, ok := client.ParsePeerTurnPrompt(overlap, true)
	if !ok || gotOverlap == nil {
		t.Fatalf("expected overlap notice to parse")
	}
	if !gotOverlap.OverlapNotice || !gotOverlap.Steered || gotOverlap.Kind != protocol.PeerMsgAlert || gotOverlap.MessageID != "" {
		t.Fatalf("unexpected overlap trigger flags: %+v", gotOverlap)
	}
	wantOverlapBody := "internal/daemon/router.go is also touched or claimed by sess_b(Beta); coordinate before overwriting."
	if gotOverlap.Body != wantOverlapBody {
		t.Fatalf("overlap Body = %q, want %q", gotOverlap.Body, wantOverlapBody)
	}

	// 4. Normal human prompts and malformed inputs return (nil, false).
	nonPeerCases := []string{
		"",
		"   ",
		"Please fix the failing tests in internal/client",
		"Why does <skein_peer_message> show up in my transcript?",
		`<skein_peer_message id="unclosed" from="sess_a">missing closing tag`,
		`<skein_peer_message id="unclosed-quote from="sess_a">body</skein_peer_message>`,
		`<skein_peer_message_extra id="1">body</skein_peer_message>`,
		`[skein peer overlap_extra] not a conflict steer`,
	}
	for _, tc := range nonPeerCases {
		if trig, matched := client.ParsePeerTurnPrompt(tc, false); matched || trig != nil {
			t.Fatalf("expected non-peer prompt %q to return (nil, false), got (%+v, %v)", tc, trig, matched)
		}
	}
}

func TestResolvePeerDirectionAndCounterpart(t *testing.T) {
	presences := map[string]protocol.PeerPresence{
		"sess_b": {
			SessionID: "sess_b",
			Title:     "Beta Presence",
			Harness:   protocol.HarnessOpenCode,
			Branch:    "feat/beta-pres",
		},
		"sess_c": {
			SessionID: "sess_c",
			Harness:   protocol.HarnessAntigravity,
		},
	}
	sessions := map[string]protocol.Session{
		"sess_b": {
			ID:            "sess_b",
			Title:         "Beta Session",
			Harness:       protocol.HarnessCodex,
			SourceContext: &protocol.SessionSourceContext{Branch: "feat/beta-sess"},
		},
		"sess_c": {
			ID:            "sess_c",
			Title:         "Gamma Session",
			Harness:       protocol.HarnessOMP,
			SourceContext: &protocol.SessionSourceContext{Branch: "feat/gamma-ctx"},
		},
	}

	// 1. Direct incoming.
	inMsg := protocol.PeerMessage{
		ID:            "pm-in",
		FromSessionID: "sess_c",
		FromTitle:     "",
		ToSessionID:   "sess_a",
		Kind:          protocol.PeerMsgQuestion,
	}
	if dir := client.ResolvePeerDirection("sess_a", inMsg); dir != client.PeerDirectionIncoming {
		t.Fatalf("incoming direction = %q, want %q", dir, client.PeerDirectionIncoming)
	}
	cpIn := client.ResolvePeerCounterpart("sess_a", inMsg, presences, sessions)
	if cpIn.Direction != client.PeerDirectionIncoming ||
		cpIn.SessionID != "sess_c" ||
		cpIn.Title != "Gamma Session" ||
		cpIn.Harness != protocol.HarnessAntigravity ||
		cpIn.Branch != "feat/gamma-ctx" {
		t.Fatalf("unexpected incoming counterpart: %+v", cpIn)
	}

	// 2. Direct outgoing resolves recipient and enriches harness/branch from presence & session.
	outMsg := protocol.PeerMessage{
		ID:            "pm-out",
		FromSessionID: "sess_a",
		FromTitle:     "Alpha",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha",
		ToSessionID:   "sess_b",
		ToTitle:       "Beta Explicit",
		Kind:          protocol.PeerMsgAnswer,
	}
	if dir := client.ResolvePeerDirection("sess_a", outMsg); dir != client.PeerDirectionOutgoing {
		t.Fatalf("outgoing direction = %q, want %q", dir, client.PeerDirectionOutgoing)
	}
	cpOut := client.ResolvePeerCounterpart("sess_a", outMsg, presences, sessions)
	if cpOut.Direction != client.PeerDirectionOutgoing ||
		cpOut.SessionID != "sess_b" ||
		cpOut.Title != "Beta Explicit" ||
		cpOut.Harness != protocol.HarnessOpenCode ||
		cpOut.Branch != "feat/beta-pres" {
		t.Fatalf("unexpected outgoing counterpart: %+v", cpOut)
	}

	// 3. Broadcast incoming vs broadcast outgoing.
	bcastMsg := protocol.PeerMessage{
		ID:            "pm-bcast",
		FromSessionID: "sess_a",
		FromTitle:     "Alpha",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha",
		ToSessionID:   "",
		Kind:          protocol.PeerMsgInfo,
	}
	if dir := client.ResolvePeerDirection("sess_b", bcastMsg); dir != client.PeerDirectionBroadcastIn {
		t.Fatalf("broadcast_in direction = %q, want %q", dir, client.PeerDirectionBroadcastIn)
	}
	if dir := client.ResolvePeerDirection("sess_a", bcastMsg); dir != client.PeerDirectionBroadcastOut {
		t.Fatalf("broadcast_out direction = %q, want %q", dir, client.PeerDirectionBroadcastOut)
	}
	cpBcastOut := client.ResolvePeerCounterpart("sess_a", bcastMsg, presences, sessions)
	if cpBcastOut.Direction != client.PeerDirectionBroadcastOut ||
		cpBcastOut.SessionID != "sess_a" ||
		cpBcastOut.Harness != protocol.HarnessCodex ||
		cpBcastOut.Branch != "feat/alpha" {
		t.Fatalf("unexpected broadcast_out counterpart: %+v", cpBcastOut)
	}
	if dir := client.ResolvePeerDirection("", bcastMsg); dir != client.PeerDirectionBroadcastIn {
		t.Fatalf("empty currentSessionID broadcast direction = %q, want %q", dir, client.PeerDirectionBroadcastIn)
	}
}

func TestSummarizePeerBody(t *testing.T) {
	if got := client.SummarizePeerBody("   \n\t  ", 0); got != "" {
		t.Fatalf("expected empty summary for whitespace body, got %q", got)
	}
	gotFirst := client.SummarizePeerBody("\n\n  First\t  line   here \nSecond line ignored", 96)
	if gotFirst != "First line here" {
		t.Fatalf("SummarizePeerBody first line = %q, want %q", gotFirst, "First line here")
	}

	longCJK := strings.Repeat("跨端协作状态投影", 20) // 160 runes
	gotDefault := client.SummarizePeerBody(longCJK, 0)
	if !utf8.ValidString(gotDefault) || utf8.RuneCountInString(gotDefault) != 96 || !strings.HasSuffix(gotDefault, "…") {
		t.Fatalf("default 96-rune CJK truncation failed: len=%d val=%q", utf8.RuneCountInString(gotDefault), gotDefault)
	}

	gotCustom := client.SummarizePeerBody("Hello world from peer session", 12)
	if !strings.HasSuffix(gotCustom, "…") || utf8.RuneCountInString(gotCustom) > 12 {
		t.Fatalf("custom truncation failed: %q", gotCustom)
	}
}

func TestResolvePeerReplyContext(t *testing.T) {
	all := []protocol.PeerMessage{
		{
			ID:            "pmsg_1",
			FromSessionID: "sess_a",
			FromTitle:     "Alpha Router",
			FromHarness:   protocol.HarnessCodex,
			FromBranch:    "feat/alpha",
			Kind:          protocol.PeerMsgQuestion,
			Body:          "\nAre you modifying router.go right now?\nSecond line detail.",
		},
		{
			ID:            "pmsg_title_only",
			FromSessionID: "sess_t",
			FromTitle:     "Title Only Peer",
			Kind:          protocol.PeerMsgInfo,
			Body:          strings.Repeat("a", 100),
		},
		{
			ID:            "pmsg_enrich",
			FromSessionID: "sess_e",
			Kind:          protocol.PeerMsgInfo,
			Body:          "Enrich sender from presence/session",
		},
	}
	presences := map[string]protocol.PeerPresence{
		"sess_e": {SessionID: "sess_e", Harness: protocol.HarnessOMP, Branch: "feat/omp-branch"},
	}

	// 1. Standard [harness · branch] sender tag + first-line preview.
	reply1 := protocol.PeerMessage{ID: "pmsg_2", ReplyToID: "pmsg_1", Kind: protocol.PeerMsgAnswer}
	ctx1, ok := client.ResolvePeerReplyContext(reply1, all, presences, nil)
	if !ok {
		t.Fatalf("expected reply context for pmsg_1")
	}
	if ctx1.MessageID != "pmsg_1" ||
		ctx1.SenderSessionID != "sess_a" ||
		ctx1.SenderTag != "[codex · feat/alpha]" ||
		ctx1.Preview != "Are you modifying router.go right now?" {
		t.Fatalf("unexpected reply context 1: %+v", ctx1)
	}

	// 2. Fallback to [title] and 72-char preview truncation.
	reply2 := protocol.PeerMessage{ID: "pmsg_3", ReplyToID: "pmsg_title_only"}
	ctx2, ok := client.ResolvePeerReplyContext(reply2, all, nil, nil)
	if !ok {
		t.Fatalf("expected reply context for pmsg_title_only")
	}
	if ctx2.SenderTag != "[Title Only Peer]" || utf8.RuneCountInString(ctx2.Preview) != 72 || !strings.HasSuffix(ctx2.Preview, "…") {
		t.Fatalf("unexpected reply context 2: %+v", ctx2)
	}

	// 3. Enriched from presence map.
	reply3 := protocol.PeerMessage{ID: "pmsg_4", ReplyToID: "pmsg_enrich"}
	ctx3, ok := client.ResolvePeerReplyContext(reply3, all, presences, nil)
	if !ok || ctx3.SenderTag != "[omp · feat/omp-branch]" {
		t.Fatalf("unexpected enriched reply context 3: ok=%v ctx=%+v", ok, ctx3)
	}

	// 4. Missing or empty ReplyToID returns false.
	if _, ok := client.ResolvePeerReplyContext(protocol.PeerMessage{ID: "pmsg_5"}, all, nil, nil); ok {
		t.Fatal("expected false for empty ReplyToID")
	}
	if _, ok := client.ResolvePeerReplyContext(protocol.PeerMessage{ID: "pmsg_6", ReplyToID: "does-not-exist"}, all, nil, nil); ok {
		t.Fatal("expected false for unknown ReplyToID")
	}
}

func TestSynthesizePeerMessageFromTrigger(t *testing.T) {
	ts := time.Date(2026, 12, 12, 13, 0, 0, 0, time.UTC)
	turnMsg := client.TimelineMessage{
		ID:        "turn-t2-10",
		Seq:       10,
		TurnID:    "t2",
		Role:      protocol.RoleUser,
		Timestamp: ts,
	}

	// 1. Orphan peer XML trigger.
	trig := &client.PeerTurnTrigger{
		MessageID:     "pmsg_orphan",
		FromSessionID: "sess_a",
		FromTitle:     "Alpha",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha",
		Kind:          protocol.PeerMsgQuestion,
		ReplyToID:     "pmsg_0",
		Body:          "Can we share pkg/protocol?",
		Artifacts:     []string{"pkg/protocol/entities.go"},
		HopDepth:      1,
	}
	pm := client.SynthesizePeerMessageFromTrigger("sess_b", turnMsg, trig)
	if pm.ID != "pmsg_orphan" ||
		pm.FromSessionID != "sess_a" ||
		pm.FromTitle != "Alpha" ||
		pm.FromHarness != protocol.HarnessCodex ||
		pm.FromBranch != "feat/alpha" ||
		pm.ToSessionID != "sess_b" ||
		pm.Kind != protocol.PeerMsgQuestion ||
		pm.ReplyToID != "pmsg_0" ||
		pm.Body != "Can we share pkg/protocol?" ||
		!slices.Equal(pm.Artifacts, []string{"pkg/protocol/entities.go"}) ||
		pm.HopDepth != 1 ||
		pm.DeliveredSeq != 10 ||
		!pm.CreatedAt.Equal(ts) {
		t.Fatalf("unexpected synthesized peer message: %+v", pm)
	}
	// Verify Artifacts deep-copy isolation.
	trig.Artifacts[0] = "mutated"
	if pm.Artifacts[0] != "pkg/protocol/entities.go" {
		t.Fatal("synthesized PeerMessage.Artifacts aliased trigger slice")
	}

	// 2. Overlap steer trigger.
	overlapTrig := &client.PeerTurnTrigger{
		Kind:          protocol.PeerMsgAlert,
		Body:          "router.go is also touched by sess_a",
		Steered:       true,
		OverlapNotice: true,
	}
	overlapMsg := client.TimelineMessage{
		ID:        "steer-t2-12",
		Seq:       12,
		TurnID:    "t2",
		Role:      protocol.RoleUser,
		Steered:   true,
		Timestamp: ts.Add(time.Second),
	}
	opm := client.SynthesizePeerMessageFromTrigger("sess_b", overlapMsg, overlapTrig)
	if opm.ID != "overlap-steer-t2-12" ||
		opm.Kind != protocol.PeerMsgAlert ||
		opm.ToSessionID != "sess_b" ||
		opm.Body != "router.go is also touched by sess_a" ||
		opm.DeliveredSeq != 12 {
		t.Fatalf("unexpected synthesized overlap peer message: %+v", opm)
	}
}

func TestResolvePeerSelvedgeMark(t *testing.T) {
	tests := []struct {
		name    string
		dir     client.PeerDirection
		kind    protocol.PeerMessageKind
		steered bool
		want    client.PeerSelvedgeMark
	}{
		{"incoming info", client.PeerDirectionIncoming, protocol.PeerMsgInfo, false, client.PeerMarkArrive},
		{"incoming question", client.PeerDirectionIncoming, protocol.PeerMsgQuestion, false, client.PeerMarkArrive},
		{"incoming alert non-steered", client.PeerDirectionIncoming, protocol.PeerMsgAlert, false, client.PeerMarkArrive},
		{"incoming alert steered snag", client.PeerDirectionIncoming, protocol.PeerMsgAlert, true, client.PeerMarkSnag},
		{"outgoing alert steered snag", client.PeerDirectionOutgoing, protocol.PeerMsgAlert, true, client.PeerMarkSnag},
		{"broadcast_in alert steered snag", client.PeerDirectionBroadcastIn, protocol.PeerMsgAlert, true, client.PeerMarkSnag},
		{"outgoing question", client.PeerDirectionOutgoing, protocol.PeerMsgQuestion, false, client.PeerMarkDepart},
		{"outgoing steered question", client.PeerDirectionOutgoing, protocol.PeerMsgQuestion, true, client.PeerMarkDepart},
		{"broadcast_in info", client.PeerDirectionBroadcastIn, protocol.PeerMsgInfo, false, client.PeerMarkSpanIn},
		{"broadcast_out info", client.PeerDirectionBroadcastOut, protocol.PeerMsgInfo, false, client.PeerMarkSpanOut},
		{"empty dir defaults arrive", "", protocol.PeerMsgHandoff, false, client.PeerMarkArrive},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := client.ResolvePeerSelvedgeMark(tc.dir, tc.kind, tc.steered); got != tc.want {
				t.Fatalf("ResolvePeerSelvedgeMark(%q, %q, %v) = %q, want %q", tc.dir, tc.kind, tc.steered, got, tc.want)
			}
		})
	}
}

func TestResolvePeerCoupling(t *testing.T) {
	trig1 := &client.PeerTurnTrigger{MessageID: "pmsg-1", FromSessionID: "sess-a", Kind: protocol.PeerMsgQuestion}
	trig2 := &client.PeerTurnTrigger{MessageID: "pmsg-2", FromSessionID: "sess-a", Kind: protocol.PeerMsgQuestion}
	trigEmpty := &client.PeerTurnTrigger{FromSessionID: "sess-a", Kind: protocol.PeerMsgQuestion}
	trigOverlap := &client.PeerTurnTrigger{MessageID: "pmsg-1", OverlapNotice: true, Kind: protocol.PeerMsgAlert}

	tests := []struct {
		name            string
		peerMsgID       string
		woke            bool
		nextIsAssistant bool
		nextTrigger     *client.PeerTurnTrigger
		nextDone        bool
		want            client.PeerCoupling
	}{
		{"not woke", "pmsg-1", false, true, trig1, false, client.PeerCoupling{}},
		{"next not assistant", "pmsg-1", true, false, trig1, false, client.PeerCoupling{}},
		{"nil trigger", "pmsg-1", true, true, nil, false, client.PeerCoupling{}},
		{"overlap trigger never couples", "pmsg-1", true, true, trigOverlap, false, client.PeerCoupling{}},
		{"id mismatch", "pmsg-1", true, true, trig2, false, client.PeerCoupling{}},
		{"exact id match live", "pmsg-1", true, true, trig1, false, client.PeerCoupling{Coupled: true, Live: true}},
		{"exact id match settled", "pmsg-1", true, true, trig1, true, client.PeerCoupling{Coupled: true, Live: false}},
		{"empty trigger id adjacency fallback", "pmsg-1", true, true, trigEmpty, false, client.PeerCoupling{Coupled: true, Live: true}},
		{"empty card id adjacency fallback", "", true, true, trig1, true, client.PeerCoupling{Coupled: true, Live: false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := client.ResolvePeerCoupling(tc.peerMsgID, tc.woke, tc.nextIsAssistant, tc.nextTrigger, tc.nextDone); got != tc.want {
				t.Fatalf("ResolvePeerCoupling = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPeerHopKnots(t *testing.T) {
	cases := [][2]int{{-1, 0}, {0, 0}, {1, 0}, {2, 1}, {3, 2}, {4, 2}, {8, 2}}
	for _, tc := range cases {
		if got := client.PeerHopKnots(tc[0]); got != tc[1] {
			t.Fatalf("PeerHopKnots(%d) = %d, want %d", tc[0], got, tc[1])
		}
	}
}

func TestPeerDirectionHelpersAndOutgoingCounterpartToFieldsPriority(t *testing.T) {
	if !client.IsPeerDirectionOutgoing(client.PeerDirectionOutgoing) ||
		!client.IsPeerDirectionOutgoing(client.PeerDirectionBroadcastOut) ||
		client.IsPeerDirectionOutgoing(client.PeerDirectionIncoming) ||
		client.IsPeerDirectionOutgoing(client.PeerDirectionBroadcastIn) {
		t.Fatal("IsPeerDirectionOutgoing mismatch")
	}
	if !client.IsPeerDirectionBroadcast(client.PeerDirectionBroadcastIn) ||
		!client.IsPeerDirectionBroadcast(client.PeerDirectionBroadcastOut) ||
		client.IsPeerDirectionBroadcast(client.PeerDirectionIncoming) ||
		client.IsPeerDirectionBroadcast(client.PeerDirectionOutgoing) {
		t.Fatal("IsPeerDirectionBroadcast mismatch")
	}

	presences := map[string]protocol.PeerPresence{
		"sess_b": {SessionID: "sess_b", Harness: protocol.HarnessOpenCode, Branch: "feat/presence", Title: "Presence Beta"},
	}
	sessions := map[string]protocol.Session{
		"sess_b": {ID: "sess_b", Harness: protocol.HarnessCodex, Title: "Session Beta", SourceContext: &protocol.SessionSourceContext{Branch: "feat/session"}},
	}
	msg := protocol.PeerMessage{
		ID:            "pm-out-to",
		FromSessionID: "sess_a",
		ToSessionID:   "sess_b",
		ToTitle:       "Explicit Beta",
		ToHarness:     protocol.HarnessOMP,
		ToBranch:      "feat/explicit",
		Kind:          protocol.PeerMsgAnswer,
	}
	cp := client.ResolvePeerCounterpart("sess_a", msg, presences, sessions)
	if cp.Direction != client.PeerDirectionOutgoing ||
		cp.SessionID != "sess_b" ||
		cp.Title != "Explicit Beta" ||
		cp.Harness != protocol.HarnessOMP ||
		cp.Branch != "feat/explicit" {
		t.Fatalf("expected ToHarness/ToBranch priority on outgoing counterpart, got %+v", cp)
	}

	// Clearing explicit To fields falls back to presence/session enrichment.
	msg.ToHarness = ""
	msg.ToBranch = ""
	cpFallback := client.ResolvePeerCounterpart("sess_a", msg, presences, sessions)
	if cpFallback.Harness != protocol.HarnessOpenCode || cpFallback.Branch != "feat/presence" {
		t.Fatalf("expected presence fallback when To fields absent, got %+v", cpFallback)
	}
}

func TestSummarizePeerPreview(t *testing.T) {
	if got := client.SummarizePeerPreview(" \n\t\r\n ", 0); got != "" {
		t.Fatalf("expected empty preview, got %q", got)
	}
	body := "\n# Short title\n\n> quoted detail line\n  second   line  \n"
	want := "Short title quoted detail line second line"
	if got := client.SummarizePeerPreview(body, 0); got != want {
		t.Fatalf("SummarizePeerPreview = %q, want %q", got, want)
	}
	// Ensure existing first-line-only helper remains unchanged for legacy callers.
	if got := client.SummarizePeerBody(body, 0); got != "# Short title" {
		t.Fatalf("SummarizePeerBody changed unexpectedly: %q", got)
	}
	longCJK := strings.Repeat("跨端协作预览", 60) // 420 runes
	gotDefault := client.SummarizePeerPreview(longCJK, 0)
	if !utf8.ValidString(gotDefault) || utf8.RuneCountInString(gotDefault) != 180 || !strings.HasSuffix(gotDefault, "…") {
		t.Fatalf("default 180-rune truncation failed: len=%d val=%q", utf8.RuneCountInString(gotDefault), gotDefault)
	}
	gotCustom := client.SummarizePeerPreview("alpha beta gamma delta", 10)
	if utf8.RuneCountInString(gotCustom) != 10 || !strings.HasSuffix(gotCustom, "…") {
		t.Fatalf("custom truncation failed: %q", gotCustom)
	}
}

func TestIndexPeerRepliesByParentID(t *testing.T) {
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	presences := map[string]protocol.PeerPresence{
		"sess_a": {SessionID: "sess_a", Harness: protocol.HarnessOMP, Branch: "feat/latest"},
	}
	all := []protocol.PeerMessage{
		{
			ID:            "r1",
			FromSessionID: "sess_b",
			ToSessionID:   "sess_a",
			ReplyToID:     "parent-1",
			Body:          "first reply",
			DeliveredSeq:  1,
			CreatedAt:     base,
		},
		{
			ID:            "r2",
			FromSessionID: "sess_a",
			ToSessionID:   "sess_b",
			ReplyToID:     " parent-1 ",
			Body:          "# Latest\nsecond reply body",
			DeliveredSeq:  2,
			CreatedAt:     base.Add(time.Minute),
		},
		{
			ID:            "r3",
			FromSessionID: "sess_b",
			ToSessionID:   "sess_a",
			ReplyToID:     "parent-2",
			Body:          "only reply",
			DeliveredSeq:  3,
			CreatedAt:     base.Add(2 * time.Minute),
		},
	}
	got := client.IndexPeerRepliesByParentID("sess_a", all, presences, nil)
	p1, ok := got["parent-1"]
	if !ok || p1.Count != 2 || p1.LatestMessageID != "r2" ||
		p1.LatestSenderID != "sess_a" || p1.LatestSenderTag != "[omp · feat/latest]" ||
		p1.LatestDirection != client.PeerDirectionOutgoing ||
		p1.LatestPreview != "Latest second reply body" {
		t.Fatalf("unexpected parent-1 summary: %+v", p1)
	}
	p2, ok := got["parent-2"]
	if !ok || p2.Count != 1 || p2.LatestMessageID != "r3" ||
		p2.LatestDirection != client.PeerDirectionIncoming || p2.LatestPreview != "only reply" {
		t.Fatalf("unexpected parent-2 summary: %+v", p2)
	}

	// Zero timestamps fall back to deliveredSeq, then original order.
	seqOnly := []protocol.PeerMessage{
		{ID: "a", ReplyToID: "p", Body: "seq 5", DeliveredSeq: 5},
		{ID: "b", ReplyToID: "p", Body: "seq 8", DeliveredSeq: 8},
		{ID: "c", ReplyToID: "p", Body: "seq 8 later", DeliveredSeq: 8},
	}
	gotSeq := client.IndexPeerRepliesByParentID("sess_a", seqOnly, nil, nil)["p"]
	if gotSeq.Count != 3 || gotSeq.LatestMessageID != "c" || gotSeq.LatestPreview != "seq 8 later" {
		t.Fatalf("seq fallback summary mismatch: %+v", gotSeq)
	}
}
