package client_test

import (
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func assertAllTimelineKeysUniqueAndNonEmpty(t *testing.T, items []client.TimelineRenderItem) {
	t.Helper()
	seen := make(map[string]int, len(items))
	for i, item := range items {
		k := strings.TrimSpace(item.Key)
		if k == "" {
			t.Fatalf("items[%d] (%s) has empty Key", i, item.Kind)
		}
		if prevIdx, exists := seen[k]; exists {
			t.Fatalf("duplicate TimelineRenderItem.Key %q at indices %d and %d: %+v", k, prevIdx, i, items)
		}
		seen[k] = i
	}
}

func TestBuildInterleavedTimeline_UniqueKeysAcrossDuplicatesAndRunningPlaceholders(t *testing.T) {
	base := time.Date(2026, 12, 13, 2, 0, 0, 0, time.UTC)

	t.Run("duplicate turnID user messages while running with flushed synthetic assistant", func(t *testing.T) {
		tl := &client.SessionTimeline{
			SessionID: "sess-dup-turn",
			Messages: []client.TimelineMessage{
				{ID: "u1", Seq: 1, TurnID: "t-dup", Role: protocol.RoleUser, Content: "First user on t-dup", Timestamp: base},
				{ID: "u2", Seq: 3, TurnID: "t-other", Role: protocol.RoleUser, Content: "Flushes t-dup thought", Timestamp: base.Add(2 * time.Second)},
				{ID: "a2", Seq: 4, TurnID: "t-other", Role: protocol.RoleAssistant, Content: "Reply other", Timestamp: base.Add(3 * time.Second)},
				{ID: "u3", Seq: 5, TurnID: "t-dup", Role: protocol.RoleUser, Content: "Repeated t-dup at tail", Timestamp: base.Add(4 * time.Second)},
			},
			Thoughts: []client.ThoughtBlock{
				{ThoughtID: "th1", Seq: 2, TurnID: "t-dup", Content: "Early thought", Completed: false, Timestamp: base.Add(time.Second)},
			},
		}
		items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, true)
		assertAllTimelineKeysUniqueAndNonEmpty(t, items)

		pendingKeyCount := 0
		for _, item := range items {
			if item.Key == "asst-pending-sess-dup-turn-t-dup" {
				pendingKeyCount++
			}
		}
		if pendingKeyCount != 1 {
			t.Fatalf("expected asst-pending-sess-dup-turn-t-dup emitted at most once, got %d in %+v", pendingKeyCount, items)
		}
	})

	t.Run("duplicate TimelineMessage IDs and Seq values", func(t *testing.T) {
		tl := &client.SessionTimeline{
			SessionID: "sess-dup-msg",
			Messages: []client.TimelineMessage{
				{ID: "m-same", Seq: 10, TurnID: "t1", Role: protocol.RoleUser, Content: "Msg A", Timestamp: base},
				{ID: "m-same", Seq: 10, TurnID: "t1", Role: protocol.RoleUser, Content: "Msg B", Timestamp: base.Add(time.Second)},
				{ID: "a-same", Seq: 11, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Asst A", Timestamp: base.Add(2 * time.Second)},
				{ID: "a-same", Seq: 11, TurnID: "t1", Role: protocol.RoleAssistant, Content: "Asst B", Timestamp: base.Add(3 * time.Second)},
				{ID: "sys-same", Seq: 12, Role: protocol.RoleSystem, Content: "Sys A", Timestamp: base.Add(4 * time.Second)},
				{ID: "sys-same", Seq: 12, Role: protocol.RoleSystem, Content: "Sys B", Timestamp: base.Add(5 * time.Second)},
			},
			Optimistic: []client.OptimisticMessage{
				{ClientMsgID: "cmsg-dup", SessionID: "sess-dup-msg", Kind: client.OptimisticKindTurnStart, Text: "Opt 1"},
				{ClientMsgID: "cmsg-dup", SessionID: "sess-dup-msg", Kind: client.OptimisticKindTurnStart, Text: "Opt 2"},
			},
		}
		items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, true)
		if len(items) < 8 {
			t.Fatalf("expected all duplicate messages preserved with disambiguated keys, got %d", len(items))
		}
		assertAllTimelineKeysUniqueAndNonEmpty(t, items)
	})

	t.Run("duplicate PeerMessage IDs", func(t *testing.T) {
		tl := &client.SessionTimeline{
			SessionID: "sess-dup-peer",
			Messages: []client.TimelineMessage{
				{ID: "u1", Seq: 1, TurnID: "t1", Role: protocol.RoleUser, Content: "Hello", Timestamp: base},
			},
			PeerMessages: []protocol.PeerMessage{
				{ID: "pm-dup", DeliveredSeq: 2, Kind: protocol.PeerMsgInfo, Body: "First delivery", CreatedAt: base.Add(time.Second)},
				{ID: "pm-dup", DeliveredSeq: 3, Kind: protocol.PeerMsgInfo, Body: "Duplicate delivery", CreatedAt: base.Add(2 * time.Second)},
			},
		}
		items := client.BuildInterleavedTimeline(tl, protocol.HarnessCodex, nil, false)
		assertAllTimelineKeysUniqueAndNonEmpty(t, items)

		peerKeys := []string{}
		for _, item := range items {
			if item.Kind == client.TimelineKindPeer {
				peerKeys = append(peerKeys, item.Key)
			}
		}
		if len(peerKeys) != 2 || peerKeys[0] != "peer-pm-dup" || peerKeys[1] != "peer-pm-dup#dup1" {
			t.Fatalf("expected [peer-pm-dup, peer-pm-dup#dup1], got %v", peerKeys)
		}
	})
}
