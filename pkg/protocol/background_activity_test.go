package protocol

import "testing"

func TestNormalizeAndSummarizeBackgroundActivities(t *testing.T) {
	items := NormalizeBackgroundActivities([]BackgroundActivity{
		{ID: " ", Kind: BackgroundActivityCommand},
		{ID: "b", Kind: BackgroundActivityCommand, Title: "second", StartedAtMs: 2000},
		{ID: "a", Kind: BackgroundActivitySubagent, Title: "first", StartedAtMs: 1000},
		{ID: "a", Kind: BackgroundActivitySubagent, SourceToolID: "tool-1", StartedAtMs: 1500},
		{ID: "c", Kind: BackgroundActivityKind("unknown"), Title: "fallback"},
		{ID: "p", Kind: BackgroundActivityPeerWatch, Title: "watch", StartedAtMs: 1200},
	})
	if len(items) != 4 {
		t.Fatalf("len(items) = %d, want 4: %+v", len(items), items)
	}
	if items[0].ID != "a" || items[0].StartedAtMs != 1000 || items[0].SourceToolID != "tool-1" {
		t.Fatalf("unexpected merged item[0]: %+v", items[0])
	}
	if items[1].ID != "p" || items[2].ID != "b" || items[3].ID != "c" || items[3].Kind != BackgroundActivityCommand {
		t.Fatalf("unexpected sort/kind order: %+v", items)
	}
	sub, tools := SummarizeBackgroundActivities(items)
	if sub != 1 || tools != 3 {
		t.Fatalf("SummarizeBackgroundActivities = (%d, %d), want (1, 3)", sub, tools)
	}
	if !EqualBackgroundActivities(items, NormalizeBackgroundActivities(items)) {
		t.Fatal("NormalizeBackgroundActivities must be idempotent")
	}
}
