package client

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/xinghe98/skein/pkg/protocol"
)

type collabFixtureSuite struct {
	SchemaVersion int                 `json:"schema_version"`
	Cases         []collabFixtureCase `json:"cases"`
}

type collabFixtureCase struct {
	ID          string                     `json:"id"`
	Description string                     `json:"description"`
	ToolCalls   []ToolCallState            `json:"tool_calls"`
	WorkLog     []protocol.WorkLogPayload  `json:"work_log"`
	Expected    collabFixtureExpectedBlock `json:"expected"`
}

type collabFixtureExpectedBlock struct {
	SubagentCount int                         `json:"subagent_count"`
	ToolCount     int                         `json:"tool_count"`
	TotalCount    int                         `json:"total_count"`
	Items         []collabFixtureExpectedItem `json:"items"`
}

type collabFixtureExpectedItem struct {
	ID       string           `json:"id"`
	Category ActivityCategory `json:"category"`
	Title    string           `json:"title"`
	Collab   *SubagentCollab  `json:"collab"`
}

func TestSubagentCollabGoldenFixtures(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "spec", "fixtures", "subagent_collab_cases.json")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read golden fixture %s: %v", fixturePath, err)
	}
	var suite collabFixtureSuite
	if err := json.Unmarshal(raw, &suite); err != nil {
		t.Fatalf("unmarshal golden fixture: %v", err)
	}
	if suite.SchemaVersion != 1 || len(suite.Cases) < 10 {
		t.Fatalf("unexpected fixture suite header: schema_version=%d cases=%d", suite.SchemaVersion, len(suite.Cases))
	}

	for _, tc := range suite.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			got := SummarizeActivity(tc.ToolCalls, tc.WorkLog)
			if got.SubagentCount != tc.Expected.SubagentCount {
				t.Fatalf("SubagentCount = %d, want %d", got.SubagentCount, tc.Expected.SubagentCount)
			}
			if got.ToolCount != tc.Expected.ToolCount {
				t.Fatalf("ToolCount = %d, want %d", got.ToolCount, tc.Expected.ToolCount)
			}
			if got.TotalCount != tc.Expected.TotalCount {
				t.Fatalf("TotalCount = %d, want %d", got.TotalCount, tc.Expected.TotalCount)
			}
			if len(got.Items) != len(tc.Expected.Items) {
				t.Fatalf("len(Items) = %d, want %d; got=%+v", len(got.Items), len(tc.Expected.Items), got.Items)
			}
			for i, wantItem := range tc.Expected.Items {
				gotItem := got.Items[i]
				if gotItem.ID != wantItem.ID {
					t.Errorf("items[%d].ID = %q, want %q", i, gotItem.ID, wantItem.ID)
				}
				if gotItem.Category != wantItem.Category {
					t.Errorf("items[%d].Category = %q, want %q", i, gotItem.Category, wantItem.Category)
				}
				if gotItem.Title != wantItem.Title {
					t.Errorf("items[%d].Title = %q, want %q", i, gotItem.Title, wantItem.Title)
				}
				if !reflect.DeepEqual(gotItem.Collab, wantItem.Collab) {
					gotJSON, _ := json.MarshalIndent(gotItem.Collab, "", "  ")
					wantJSON, _ := json.MarshalIndent(wantItem.Collab, "", "  ")
					t.Fatalf("items[%d].Collab mismatch:\ngot:\n%s\nwant:\n%s", i, gotJSON, wantJSON)
				}
			}

			// Verify SubagentItems() returns only assignment subagents, never follow-ups.
			subs := got.SubagentItems()
			if len(subs) != tc.Expected.SubagentCount {
				t.Fatalf("SubagentItems() len = %d, want %d", len(subs), tc.Expected.SubagentCount)
			}
			for _, s := range subs {
				if s.Collab != nil && s.Collab.Kind == CollabKindFollowUp {
					t.Fatalf("SubagentItems() leaked follow-up item %q", s.ID)
				}
			}
		})
	}
}

func TestBoundProjectedToolInputForCollabVsRegular(t *testing.T) {
	// 1. 18 KiB invoke_subagent payload passes untouched under 24 KiB collab budget.
	brief18K := strings.Repeat("Design detail line for subagent brief.\n", 450) // ~17.5 KiB
	collab18K, err := json.Marshal(map[string]any{
		"TypeName":  "self",
		"Role":      "Core Engineer",
		"Model":     "inherit",
		"Workspace": "branch",
		"Prompt":    brief18K,
	})
	if err != nil {
		t.Fatal(err)
	}
	got18K := boundProjectedToolInputFor("invoke_subagent", "other", collab18K)
	if string(got18K) != string(collab18K) {
		t.Fatalf("expected 18 KiB invoke_subagent payload preserved verbatim (got %d bytes, want %d bytes)", len(got18K), len(collab18K))
	}

	// 2. 34 KiB invoke_subagent payload condenses <= 24 KiB, preserving all metadata + generous Prompt (not 256B!).
	brief34K := strings.Repeat("Detailed architecture requirement line 0123456789.\n", 700) // ~34 KiB
	collab34K, err := json.Marshal(map[string]any{
		"TypeName":  "self",
		"Role":      "Protocol Architect",
		"Model":     "pro",
		"Workspace": "branch",
		"Prompt":    brief34K,
	})
	if err != nil {
		t.Fatal(err)
	}
	got34K := boundProjectedToolInputFor("invoke_subagent", "other", collab34K)
	if len(got34K) > maxProjectedCollabToolInputBytes {
		t.Fatalf("condensed collab payload len = %d, want <= %d", len(got34K), maxProjectedCollabToolInputBytes)
	}
	if !json.Valid(got34K) {
		t.Fatalf("condensed collab payload is invalid JSON")
	}
	var decoded map[string]any
	if err := json.Unmarshal(got34K, &decoded); err != nil {
		t.Fatalf("unmarshal condensed collab payload: %v", err)
	}
	if decoded["Role"] != "Protocol Architect" || decoded["Model"] != "pro" || decoded["Workspace"] != "branch" {
		t.Fatalf("collab metadata lost during condensation: %+v", decoded)
	}
	promptStr, _ := decoded["Prompt"].(string)
	if len(promptStr) < 16*1024 {
		t.Fatalf("expected generous narrative budget (>=16 KiB) for Prompt, got %d bytes", len(promptStr))
	}
	if decoded["_truncated"] != true || int(decoded["_original_bytes"].(float64)) != len(collab34K) {
		t.Fatalf("missing truncation markers: %+v", decoded)
	}

	// 3. Regular write_file > 4 KiB stays bounded at maxProjectedToolInputBytes (4096B).
	writePayload, _ := json.Marshal(map[string]any{
		"Path":    "internal/client/projection.go",
		"Content": strings.Repeat("source line\n", 1000),
	})
	gotWrite := boundProjectedToolInputFor("write_file", "edit", writePayload)
	if len(gotWrite) > maxProjectedToolInputBytes {
		t.Fatalf("regular tool payload len = %d, want <= %d", len(gotWrite), maxProjectedToolInputBytes)
	}
}

func TestCompactSnapshotForMobileCompactsHistoricalCollabWithoutDroppingSections(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	longTask := strings.Repeat("Task requirement details for colleague work. ", 50)        // ~2250 chars
	longContext := strings.Repeat("Background context about the architecture. ", 35)      // ~1435 chars
	longRules := strings.Repeat("- Never touch unrelated sibling files in worktree.\n", 20) // ~980 chars
	longHandoff := strings.Repeat("Handoff summary paragraph with verification results. ", 30)
	longFollowUp := strings.Repeat("Follow-up instruction for edge case handling. ", 15)
	longUpdate := strings.Repeat("Running agent test suite iteration step ", 10)
	longSubTask := strings.Repeat("Verify contract alignment across desktop and mobile. ", 10)

	brief := fmt.Sprintf("## Task\n%s\n\n## Context\n%s\n\n## IMPORTANT WORKSPACE SAFETY RULES\n%s", longTask, longContext, longRules)

	makeCollabItem := func(id string, ord int) ActivityItem {
		return ActivityItem{
			ID:       id,
			TurnID:   "turn-1",
			Category: ActivityCategorySubagent,
			Kind:     "subagent",
			Name:     "invoke_subagent",
			Title:    fmt.Sprintf("Engineer %d", ord),
			Status:   "done",
			Collab: &SubagentCollab{
				Kind:           CollabKindAssignment,
				DisplayName:    fmt.Sprintf("Engineer %d", ord),
				NameSource:     "role",
				Monogram:       fmt.Sprintf("E%d", ord),
				Ordinal:        ord,
				ToneIndex:      (ord - 1) % 4,
				Summary:        "Build and verify feature",
				Brief:          brief,
				BriefSections:  parseBriefSections(brief),
				SubTasks:       []CollabSubTask{{Name: "SubA", Agent: "reviewer", Task: longSubTask}},
				TypeCode:       "generalist",
				ModelCode:      "same",
				WorkspaceCode:  "branch",
				Phase:          "reported",
				ConversationID: fmt.Sprintf("conv-%d", ord),
				Updates:        []CollabUpdate{{Text: longUpdate, At: t0}},
				Handoff:        longHandoff,
				FollowUps:      []CollabFollowUp{{ItemID: "fu-1", Text: longFollowUp, At: t0}},
			},
		}
	}

	// Build 65 items: index 0 is historical (older than newest 60), index 64 is recent.
	items := make([]ActivityItem, 65)
	items[0] = makeCollabItem("tc-old", 1)
	for i := 1; i < 64; i++ {
		items[i] = ActivityItem{
			ID:       fmt.Sprintf("tc-mid-%d", i),
			TurnID:   "turn-1",
			Category: ActivityCategoryTool,
			Kind:     "read",
			Title:    "read_file",
			Status:   "done",
		}
	}
	items[64] = makeCollabItem("tc-recent", 2)

	origSnap := StateSnapshot{
		Timelines: map[string]*SessionTimeline{
			"sess-1": {
				SessionID: "sess-1",
				ActivitySummary: &ActivitySummary{
					SubagentCount: 2,
					ToolCount:     63,
					TotalCount:    65,
					Items:         items,
				},
			},
		},
	}

	compact := CompactSnapshotForMobile(origSnap)
	cItems := compact.Timelines["sess-1"].ActivitySummary.Items

	// 1. Recent item (index 64) stays intact and deep-cloned.
	recent := cItems[64].Collab
	if recent == nil {
		t.Fatal("recent item Collab was nil")
	}
	if recent.Brief != brief || recent.BriefTruncated {
		t.Fatalf("recent item Brief should stay intact without truncation (truncated=%v)", recent.BriefTruncated)
	}
	if recent.Handoff != longHandoff {
		t.Fatalf("recent item Handoff should stay intact")
	}
	// Mutating compact copy must NOT alias original snapshot.
	recent.BriefSections[0].Body = "MUTATED"
	if origSnap.Timelines["sess-1"].ActivitySummary.Items[64].Collab.BriefSections[0].Body == "MUTATED" {
		t.Fatal("CompactSnapshotForMobile aliased recent Collab.BriefSections")
	}

	// 2. Historical item (index 0) preserves identity, meta, phase, conversation_id, and BriefSections, while bounding lengths.
	old := cItems[0].Collab
	if old == nil {
		t.Fatal("historical item Collab MUST NOT be nil")
	}
	if old.DisplayName != "Engineer 1" || old.Monogram != "E1" || old.Ordinal != 1 || old.ToneIndex != 0 ||
		old.TypeCode != "generalist" || old.ModelCode != "same" || old.WorkspaceCode != "branch" ||
		old.Phase != "reported" || old.ConversationID != "conv-1" || old.Summary != "Build and verify feature" {
		t.Fatalf("historical Collab lost identity/meta/phase: %+v", old)
	}
	if len(old.BriefSections) != 3 {
		t.Fatalf("historical BriefSections must NOT be dropped: got %d sections", len(old.BriefSections))
	}
	totalSecRunes := 0
	for i, sec := range old.BriefSections {
		r := utf8.RuneCountInString(sec.Body)
		if r == 0 {
			t.Errorf("historical BriefSections[%d] became empty", i)
		}
		totalSecRunes += r
	}
	if totalSecRunes > mobileHistoricalCollabBriefMaxRunes {
		t.Fatalf("historical total BriefSections runes = %d, want <= %d", totalSecRunes, mobileHistoricalCollabBriefMaxRunes)
	}
	if utf8.RuneCountInString(old.Brief) > mobileHistoricalCollabBriefMaxRunes {
		t.Fatalf("historical Brief runes = %d, want <= %d", utf8.RuneCountInString(old.Brief), mobileHistoricalCollabBriefMaxRunes)
	}
	if !old.BriefTruncated {
		t.Fatal("expected historical BriefTruncated=true after proportional trimming")
	}
	if utf8.RuneCountInString(old.Handoff) > mobileHistoricalCollabHandoffMaxRunes {
		t.Fatalf("historical Handoff runes = %d, want <= %d", utf8.RuneCountInString(old.Handoff), mobileHistoricalCollabHandoffMaxRunes)
	}
	if len(old.FollowUps) != 1 || utf8.RuneCountInString(old.FollowUps[0].Text) > mobileHistoricalCollabFollowUpMaxRunes {
		t.Fatalf("historical FollowUps not bounded to %d runes: %+v", mobileHistoricalCollabFollowUpMaxRunes, old.FollowUps)
	}
	if len(old.Updates) != 1 || utf8.RuneCountInString(old.Updates[0].Text) > mobileHistoricalCollabUpdateMaxRunes {
		t.Fatalf("historical Updates not bounded to %d runes: %+v", mobileHistoricalCollabUpdateMaxRunes, old.Updates)
	}
	if len(old.SubTasks) != 1 || utf8.RuneCountInString(old.SubTasks[0].Task) > mobileHistoricalCollabSubTaskMaxRunes {
		t.Fatalf("historical SubTasks not bounded to %d runes: %+v", mobileHistoricalCollabSubTaskMaxRunes, old.SubTasks)
	}
}

func TestProjectionPreservesLargeCollabBriefAndToneWrapAndCrossTurnFollowUp(t *testing.T) {
	ps := newProjectionStore()
	t0 := time.Date(2026, 12, 13, 13, 0, 0, 0, time.UTC)

	// 12 KiB brief (> 4 KiB regular tool cap, < 24 KiB collab cap) must survive projection intact!
	body := "## Task\nImplement cross-platform colleague cards.\n\n## Background\n" +
		strings.Repeat("Context sentence explaining existing timeline layout. ", 180) +
		"\n\n## IMPORTANT WORKSPACE SAFETY RULES\n- Never edit unrelated files.\n\n## Deliverables\n- Diff and tests."
	rawInput, err := json.Marshal(map[string]any{
		"TypeName":  "self",
		"Role":      "UI Engineer",
		"Model":     "inherit",
		"Workspace": "branch",
		"Prompt":    body,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rawInput) < 8*1024 {
		t.Fatalf("expected test input > 8 KiB, got %d", len(rawInput))
	}

	ev1, _ := protocol.NewEventEnvelope(1, 1, "sess-collab", "turn-1", t0, protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-ui",
		Name:       "invoke_subagent",
		Kind:       "other",
		Input:      rawInput,
		Status:     "running",
	})
	ev2, _ := protocol.NewEventEnvelope(2, 2, "sess-collab", "turn-1", t0.Add(time.Second), protocol.EventToolCallUpdated, protocol.ToolCallUpdatePayload{
		ToolCallID:  "tc-ui",
		Status:      "done",
		OutputDelta: `Created the following subagent: {"conversationId":"conv-ui-1"}`,
	})
	// Cross-turn follow-up in turn-2 linking back to turn-1 colleague by ConversationID.
	ev3, _ := protocol.NewEventEnvelope(3, 3, "sess-collab", "turn-2", t0.Add(time.Minute), protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-fu",
		Name:       "send_message",
		Kind:       "other",
		Input:      json.RawMessage(`{"Recipient":"conv-ui-1","Message":"Also verify mobile tablet layout."}`),
		Status:     "done",
	})

	ps.applyEvent("host-local", *ev1)
	ps.applyEvent("host-local", *ev2)
	ps.applyEvent("host-local", *ev3)

	snap := ps.snapshot(nil)
	sum := snap.Timelines["sess-collab"].ActivitySummary
	if sum == nil || sum.SubagentCount != 1 || sum.ToolCount != 0 || sum.TotalCount != 1 {
		t.Fatalf("unexpected ActivitySummary counts: %+v", sum)
	}
	uiCollab := sum.Items[0].Collab
	if uiCollab == nil {
		t.Fatal("expected Collab on projected invoke_subagent")
	}
	if uiCollab.DisplayName != "UI Engineer" || uiCollab.Monogram != "UE" || uiCollab.Phase != "dispatched" {
		t.Fatalf("unexpected projected Collab header: %+v", uiCollab)
	}
	if len(uiCollab.BriefSections) != 4 {
		t.Fatalf("expected 4 brief sections preserved through projection (task/context/rules/deliverable), got %d: %+v",
			len(uiCollab.BriefSections), uiCollab.BriefSections)
	}
	if uiCollab.BriefSections[0].Kind != "task" ||
		uiCollab.BriefSections[1].Kind != "context" ||
		uiCollab.BriefSections[2].Kind != "rules" ||
		uiCollab.BriefSections[3].Kind != "deliverable" {
		t.Fatalf("unexpected section kinds: %+v", uiCollab.BriefSections)
	}
	if !uiCollab.BriefTruncated || uiCollab.BriefOriginalBytes < 9000 {
		t.Fatalf("expected BriefTruncated=true with original bytes > 9000, got truncated=%v bytes=%d",
			uiCollab.BriefTruncated, uiCollab.BriefOriginalBytes)
	}
	totalBriefSecRunes := 0
	for _, sec := range uiCollab.BriefSections {
		totalBriefSecRunes += utf8.RuneCountInString(sec.Body)
	}
	if totalBriefSecRunes > maxCollabBriefRunes {
		t.Fatalf("total BriefSections runes = %d, want <= %d", totalBriefSecRunes, maxCollabBriefRunes)
	}
	if len(uiCollab.FollowUps) != 1 || uiCollab.FollowUps[0].Text != "Also verify mobile tablet layout." {
		t.Fatalf("expected cross-turn follow-up linked onto turn-1 colleague, got %+v", uiCollab.FollowUps)
	}

	// Verify 5 parallel siblings wrap ToneIndex 0,1,2,3,0 and cloneActivitySummary deep-clones Collab.
	var five []ToolCallState
	for i := 1; i <= 5; i++ {
		five = append(five, ToolCallState{
			ToolCallID: fmt.Sprintf("sib-%d", i),
			Seq:        uint64(i),
			TurnID:     "turn-5",
			Name:       "invoke_subagent",
			Kind:       "other",
			Input:      json.RawMessage(fmt.Sprintf(`{"Role":"Worker %d","Prompt":"Do slice %d."}`, i, i)),
			Status:     "running",
		})
	}
	sum5 := SummarizeActivity(five, nil)
	wantTones := []int{0, 1, 2, 3, 0}
	for i, wantTone := range wantTones {
		c := sum5.Items[i].Collab
		if c == nil || c.Ordinal != i+1 || c.ToneIndex != wantTone {
			t.Fatalf("sibling[%d] ordinal/tone = (%d,%d), want (%d,%d)", i, c.Ordinal, c.ToneIndex, i+1, wantTone)
		}
	}
	cloned := cloneActivitySummary(&sum5)
	cloned.Items[0].Collab.BriefSections[0].Body = "TAMPERED"
	if sum5.Items[0].Collab.BriefSections[0].Body == "TAMPERED" {
		t.Fatal("cloneActivitySummary did not deep-clone Collab.BriefSections")
	}
}

func TestWorkLogSubagentLifecycleMergeAndTelemetry(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

	runningWL := protocol.WorkLogPayload{
		EntryID: "sub-review-1",
		TurnID:  "turn-1",
		Kind:    "subagent",
		Title:   "Security Reviewer",
		Summary: "Running agent security review...",
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID:  "sess-child-rev-1",
			Role:            "review",
			Harness:         protocol.HarnessCodex,
			Model:           "gpt-5.3-codex",
			ReasoningEffort: "high",
			Ephemeral:       true,
			Prompt:          "## Task\nAudit auth token verification for timing attacks.\n\n## Rules\n- Read-only review.",
		},
	}
	doneWL := protocol.WorkLogPayload{
		EntryID:   "sub-review-1",
		TurnID:    "turn-1",
		Kind:      "subagent",
		Title:     "Security Reviewer",
		FilePaths: []string{"internal/transport/auth.go", "internal/transport/relay.go"},
		Additions: 18,
		Deletions: 4,
		Status:    "done",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID: "sess-child-rev-1",
			FinalReply:     "Verified constant-time comparison across both files. Zero issues found.",
			DurationMs:     4800,
			ActiveStreamMs: 3200,
			TTFTMs:         290,
			TokensPerSec:   82.4,
			Usage: &protocol.TokenUsage{
				InputTokens:  5000,
				CachedTokens: 3500,
				OutputTokens: 640,
				CostUSD:      0.0185,
				CostSource:   protocol.UsageCostSourceEstimated,
			},
		},
	}

	// 1. Direct SummarizeActivity merge across running -> done worklogs.
	sum := SummarizeActivity(nil, []protocol.WorkLogPayload{runningWL, doneWL})
	if sum.SubagentCount != 1 || sum.TotalCount != 1 || sum.ActiveCount != 0 || len(sum.Items) != 1 {
		t.Fatalf("unexpected summary counts: %+v", sum)
	}
	it := sum.Items[0]
	if it.Status != "done" || it.Active || it.DurationMs != 4800 || it.Additions != 18 || it.Deletions != 4 || len(it.FilePaths) != 2 {
		t.Fatalf("unexpected merged item metadata: %+v", it)
	}
	c := it.Collab
	if c == nil {
		t.Fatal("expected non-nil Collab")
	}
	if c.ChildSessionID != "sess-child-rev-1" ||
		c.Role != "review" ||
		c.Harness != protocol.HarnessCodex ||
		c.ModelDisplay != "gpt-5.3-codex" ||
		c.ModelRaw != "gpt-5.3-codex" ||
		c.Effort != "high" ||
		!c.Ephemeral ||
		c.TypeCode != "reviewer" ||
		c.DisplayName != "Security Reviewer" ||
		c.Phase != "reported" {
		t.Fatalf("unexpected SubagentCollab identity: %+v", c)
	}
	if !strings.Contains(c.Brief, "Audit auth token verification") || len(c.BriefSections) != 2 {
		t.Fatalf("expected brief + 2 parsed sections preserved across merge, got brief=%q sections=%+v", c.Brief, c.BriefSections)
	}
	if c.Handoff != "Verified constant-time comparison across both files. Zero issues found." {
		t.Fatalf("unexpected Handoff: %q", c.Handoff)
	}
	if c.Metrics == nil {
		t.Fatal("expected non-nil SubagentTelemetry")
	}
	// Codex accounting: uncached input = 5000 - 3500 = 1500, cached = 3500, output = 640, total = 5640.
	if c.Metrics.CostUSD != 0.0185 ||
		c.Metrics.CostSource != protocol.UsageCostSourceEstimated ||
		c.Metrics.TokensPerSec != 82.4 ||
		c.Metrics.ThroughputTier != ThroughputTierFast ||
		c.Metrics.InputTokens != 1500 ||
		c.Metrics.CachedTokens != 3500 ||
		c.Metrics.OutputTokens != 640 ||
		c.Metrics.TotalTokens != 5640 ||
		c.Metrics.DurationMs != 4800 ||
		c.Metrics.ActiveStreamMs != 3200 ||
		c.Metrics.TTFTMs != 290 {
		t.Fatalf("unexpected SubagentTelemetry: %+v", c.Metrics)
	}

	// Verify cloneSubagentCollab deep-clones Metrics.
	cloned := cloneSubagentCollab(c)
	cloned.Metrics.CostUSD = 999
	if c.Metrics.CostUSD == 999 {
		t.Fatal("cloneSubagentCollab aliased Metrics")
	}

	// 2. Projection EventWorkLogEntry running -> done preserves Subagent across updates
	// and falls back to computed TPS when daemon omits TokensPerSec.
	ps := newProjectionStore()
	evSess, _ := protocol.NewEventEnvelope(1, 1, "sess-parent", "", t0, protocol.EventSessionCreated, protocol.Session{
		ID:              "sess-parent",
		ProjectID:       "proj-1",
		Harness:         protocol.HarnessAntigravity,
		Model:           "gemini-2.5-pro",
		ReasoningEffort: "high",
		Status:          protocol.SessionRunning,
	})
	evWL1, _ := protocol.NewEventEnvelope(2, 2, "sess-parent", "turn-1", t0.Add(time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "sub-omp-1",
		Kind:    "subagent",
		Title:   "subagent", // generic title -> fallback to clean role display name
		Status:  "running",
		Subagent: &protocol.SubagentRunMeta{
			ChildSessionID:  "sess-child-omp",
			Role:            "sec-audit",
			Harness:         protocol.HarnessOMP,
			Model:           "claude-sonnet-4-6",
			ReasoningEffort: "medium",
			Ephemeral:       true,
			Prompt:          "Check SQLite query escaping.",
		},
	})
	evWL2, _ := protocol.NewEventEnvelope(3, 3, "sess-parent", "turn-1", t0.Add(5*time.Second), protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID:   "sub-omp-1",
		Kind:      "subagent",
		FilePaths: []string{"internal/store/sqlite.go"},
		Additions: 6,
		Deletions: 1,
		Status:    "done",
		Subagent: &protocol.SubagentRunMeta{
			FinalReply:     "All queries parameterized.",
			DurationMs:     8000,
			ActiveStreamMs: 4000,
			TTFTMs:         420,
			// TokensPerSec intentionally 0 -> derived from (output+reasoning)/ActiveStreamMs = (120+80)/4s = 50.0 (steady)
			Usage: &protocol.TokenUsage{
				InputTokens:      1000,
				CachedTokens:     2000,
				CacheWriteTokens: 300,
				OutputTokens:     120,
				ReasoningTokens:  80,
				CostUSD:          0.0042,
				CostSource:       protocol.UsageCostSourceReported,
			},
		},
	})
	ps.applyEvent("host-local", *evSess)
	ps.applyEvent("host-local", *evWL1)
	ps.applyEvent("host-local", *evWL2)

	snap := ps.snapshot(nil)
	tl := snap.Timelines["sess-parent"]
	if tl == nil || tl.ActivitySummary == nil || len(tl.ActivitySummary.Items) != 1 {
		t.Fatalf("expected 1 projected subagent item, got %+v", tl)
	}
	ompItem := tl.ActivitySummary.Items[0]
	ompCollab := ompItem.Collab
	if ompCollab == nil || ompCollab.Metrics == nil {
		t.Fatalf("expected projected Collab + Metrics, got %+v", ompItem)
	}
	if ompCollab.DisplayName != "Sec Audit" ||
		ompCollab.TypeCode != "custom" ||
		ompCollab.TypeRaw != "sec-audit" ||
		ompCollab.Harness != protocol.HarnessOMP ||
		ompCollab.ModelDisplay != "claude-sonnet-4-6" ||
		ompCollab.Effort != "medium" ||
		!ompCollab.Ephemeral ||
		ompCollab.ChildSessionID != "sess-child-omp" {
		t.Fatalf("cross-harness subagent projection mismatch: %+v", ompCollab)
	}
	if ompCollab.Metrics.TotalTokens != 3500 ||
		ompCollab.Metrics.InputTokens != 1000 ||
		ompCollab.Metrics.CachedTokens != 2000 ||
		ompCollab.Metrics.CacheWriteTokens != 300 ||
		ompCollab.Metrics.OutputTokens != 120 ||
		ompCollab.Metrics.ReasoningTokens != 80 ||
		ompCollab.Metrics.TokensPerSec != 50.0 ||
		ompCollab.Metrics.ThroughputTier != ThroughputTierSteady ||
		ompCollab.Metrics.TTFTMs != 420 ||
		ompItem.DurationMs != 8000 {
		t.Fatalf("OMP fallback telemetry mismatch: metrics=%+v dur=%d", ompCollab.Metrics, ompItem.DurationMs)
	}
	// Deep-copy guard on tl.WorkLog[0].Subagent.
	tl.WorkLog[0].Subagent.FinalReply = "TAMPERED"
	snap2 := ps.snapshot(nil)
	if snap2.Timelines["sess-parent"].WorkLog[0].Subagent.FinalReply == "TAMPERED" {
		t.Fatal("snapshot aliased WorkLog.Subagent")
	}
}

func TestNativeSubagentEnrichmentInheritsParentHarnessAndModel(t *testing.T) {
	t0 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)

	// 1. Direct EnrichSubagentCollabContext unit test.
	items := []ActivityItem{
		{
			ID:       "native-inherit",
			Category: ActivityCategorySubagent,
			Collab: &SubagentCollab{
				Kind:      CollabKindAssignment,
				ModelCode: "same",
			},
		},
		{
			ID:       "native-custom-model",
			Category: ActivityCategorySubagent,
			Collab: &SubagentCollab{
				Kind:      CollabKindAssignment,
				ModelCode: "custom",
				ModelRaw:  "gpt-5.3-codex-mini",
			},
		},
		{
			ID:       "skein-cross-harness",
			Category: ActivityCategorySubagent,
			Collab: &SubagentCollab{
				Kind:         CollabKindAssignment,
				Harness:      protocol.HarnessOMP,
				ModelDisplay: "claude-haiku-4-5",
				Effort:       "low",
			},
		},
	}
	EnrichSubagentCollabContext(items, protocol.HarnessCodex, "gpt-5.3-codex", "high")

	if items[0].Collab.Harness != protocol.HarnessCodex ||
		items[0].Collab.ModelDisplay != "gpt-5.3-codex" ||
		items[0].Collab.Effort != "high" {
		t.Fatalf("native inherit enrichment mismatch: %+v", items[0].Collab)
	}
	if items[1].Collab.Harness != protocol.HarnessCodex ||
		items[1].Collab.ModelDisplay != "gpt-5.3-codex-mini" ||
		items[1].Collab.Effort != "" {
		t.Fatalf("native custom model enrichment mismatch: %+v", items[1].Collab)
	}
	if items[2].Collab.Harness != protocol.HarnessOMP ||
		items[2].Collab.ModelDisplay != "claude-haiku-4-5" ||
		items[2].Collab.Effort != "low" {
		t.Fatalf("cross-harness subagent must not be clobbered by parent context: %+v", items[2].Collab)
	}

	// 2. Projection enrichment automatically populates native subagent harness/model/effort
	// and invalidates activityCache when session model/effort changes.
	ps := newProjectionStore()
	ev1, _ := protocol.NewEventEnvelope(1, 1, "sess-native", "", t0, protocol.EventSessionCreated, protocol.Session{
		ID:              "sess-native",
		ProjectID:       "proj-1",
		Harness:         protocol.HarnessAntigravity,
		Model:           "gemini-2.5-pro",
		ReasoningEffort: "high",
		Status:          protocol.SessionRunning,
	})
	ev2, _ := protocol.NewEventEnvelope(2, 2, "sess-native", "turn-1", t0.Add(time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-native-1",
		Name:       "invoke_subagent",
		Kind:       "other",
		Input:      json.RawMessage(`{"TypeName":"research","Role":"Explorer","Model":"inherit","Prompt":"Scan client pkg."}`),
		Status:     "running",
	})
	ps.applyEvent("host-local", *ev1)
	ps.applyEvent("host-local", *ev2)

	snap1 := ps.snapshot(nil)
	c1 := snap1.Timelines["sess-native"].ActivitySummary.Items[0].Collab
	if c1.Harness != protocol.HarnessAntigravity || c1.ModelDisplay != "gemini-2.5-pro" || c1.Effort != "high" {
		t.Fatalf("projected native subagent enrichment mismatch: %+v", c1)
	}

	// Updating session model/effort invalidates the cached ActivitySummary immediately.
	ev3, _ := protocol.NewEventEnvelope(3, 3, "sess-native", "", t0.Add(2*time.Second), protocol.EventSessionUpdated, protocol.Session{
		ID:              "sess-native",
		ProjectID:       "proj-1",
		Harness:         protocol.HarnessAntigravity,
		Model:           "gemini-2.5-flash",
		ReasoningEffort: "low",
		Status:          protocol.SessionRunning,
	})
	ps.applyEvent("host-local", *ev3)

	snap2 := ps.snapshot(nil)
	c2 := snap2.Timelines["sess-native"].ActivitySummary.Items[0].Collab
	if c2.ModelDisplay != "gemini-2.5-flash" || c2.Effort != "low" {
		t.Fatalf("expected ActivitySummary cache to refresh after model update, got %+v", c2)
	}
}

func TestExtractCollabOutputStateUnicodeCaseExpansionNoPanicAndValidUTF8Bullets(t *testing.T) {
	// U+0130 ('İ') expands from 2 UTF-8 bytes to 3 bytes under strings.ToLower();
	// repeating it before the marker previously caused a slice bounds out of range panic.
	prefix := strings.Repeat("İȺȾ", 20)
	raw := prefix + "\nCreated the following subagent: {\"conversationId\":\"conv-unicode-1\"}\n• 检查崩溃日志与内存峰值\n- Verify recovery path\n"
	cid, _, handoff, matched := extractCollabOutputState(raw, nil, time.Now().UTC())
	if !matched {
		t.Fatalf("expected matchedCreated=true")
	}
	if cid != "conv-unicode-1" {
		t.Fatalf("conversationID = %q, want conv-unicode-1", cid)
	}
	if !utf8.ValidString(handoff) {
		t.Fatalf("handoff contains invalid UTF-8: %q", handoff)
	}

	paras := extractSubstantiveParagraphs("• 第一条检查项\n* 第二条检查项\n- 第三条检查项")
	if len(paras) != 3 {
		t.Fatalf("expected 3 prose paragraphs, got %d: %+v", len(paras), paras)
	}
	for i, p := range paras {
		if !utf8.ValidString(p) {
			t.Fatalf("para[%d] invalid UTF-8: %q", i, p)
		}
	}
	if paras[0] != "第一条检查项" {
		t.Fatalf("para[0] = %q, want %q", paras[0], "第一条检查项")
	}
}
