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
