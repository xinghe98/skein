package client

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func mustUnreadJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return b
}

func TestProjectionTurnCompletedMarksUnreadAndPreservesBackfillTruth(t *testing.T) {
	base := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)

	t.Run("live events mark unread on normal completion and clear on new turn or session update", func(t *testing.T) {
		ps := newProjectionStore()
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 1, SessionSeq: 1, SessionID: "sess-live", Timestamp: base,
			Type: protocol.EventSessionCreated,
			Payload: mustUnreadJSON(t, protocol.Session{
				ID: "sess-live", ProjectID: "proj-1", Title: "Live",
				Status: protocol.SessionIdle, CreatedAt: base, UpdatedAt: base,
			}),
		})
		if ps.sessions["sess-live"].Unread {
			t.Fatal("freshly created session should start read")
		}

		// Turn started -> running, unread=false.
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 2, SessionSeq: 2, SessionID: "sess-live", TurnID: "t1", Timestamp: base.Add(time.Second),
			Type:    protocol.EventTurnStarted,
			Payload: mustUnreadJSON(t, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "go"}),
		})
		if s := ps.sessions["sess-live"]; s.Status != protocol.SessionRunning || s.Unread {
			t.Fatalf("after turn.started: status=%q unread=%v, want running/false", s.Status, s.Unread)
		}

		// Turn completed (end_turn) -> idle, unread=true.
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 3, SessionSeq: 3, SessionID: "sess-live", TurnID: "t1", Timestamp: base.Add(2 * time.Second),
			Type:    protocol.EventTurnCompleted,
			Payload: mustUnreadJSON(t, protocol.TurnCompletedPayload{TurnID: "t1", StopReason: "end_turn"}),
		})
		if s := ps.sessions["sess-live"]; s.Status != protocol.SessionIdle || !s.Unread {
			t.Fatalf("after end_turn: status=%q unread=%v, want idle/true", s.Status, s.Unread)
		}

		// Next turn started clears unread.
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 4, SessionSeq: 4, SessionID: "sess-live", TurnID: "t2", Timestamp: base.Add(3 * time.Second),
			Type:    protocol.EventTurnStarted,
			Payload: mustUnreadJSON(t, protocol.TurnStartedPayload{TurnID: "t2", Prompt: "again"}),
		})
		if s := ps.sessions["sess-live"]; s.Status != protocol.SessionRunning || s.Unread {
			t.Fatalf("after t2 start: status=%q unread=%v, want running/false", s.Status, s.Unread)
		}

		// Cancelled turn completion does NOT mark unread.
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 5, SessionSeq: 5, SessionID: "sess-live", TurnID: "t2", Timestamp: base.Add(4 * time.Second),
			Type:    protocol.EventTurnCompleted,
			Payload: mustUnreadJSON(t, protocol.TurnCompletedPayload{TurnID: "t2", StopReason: "cancelled"}),
		})
		if s := ps.sessions["sess-live"]; s.Status != protocol.SessionIdle || s.Unread {
			t.Fatalf("after cancelled: status=%q unread=%v, want idle/false", s.Status, s.Unread)
		}

		// Error turn completion sets error status and does NOT mark unread.
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 6, SessionSeq: 6, SessionID: "sess-live", TurnID: "t3", Timestamp: base.Add(5 * time.Second),
			Type:    protocol.EventTurnCompleted,
			Payload: mustUnreadJSON(t, protocol.TurnCompletedPayload{TurnID: "t3", StopReason: "error"}),
		})
		if s := ps.sessions["sess-live"]; s.Status != protocol.SessionError || s.Unread {
			t.Fatalf("after error: status=%q unread=%v, want error/false", s.Status, s.Unread)
		}

		// Normal completion marks unread; subsequent EventSessionUpdated(Unread=false) clears it.
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 7, SessionSeq: 7, SessionID: "sess-live", TurnID: "t4", Timestamp: base.Add(6 * time.Second),
			Type:    protocol.EventTurnCompleted,
			Payload: mustUnreadJSON(t, protocol.TurnCompletedPayload{TurnID: "t4", StopReason: "end_turn"}),
		})
		if !ps.sessions["sess-live"].Unread {
			t.Fatal("expected unread=true after t4 completion")
		}
		ps.applyEvent("host-local", protocol.EventEnvelope{
			Seq: 8, SessionSeq: 8, SessionID: "sess-live", Timestamp: base.Add(7 * time.Second),
			Type: protocol.EventSessionUpdated,
			Payload: mustUnreadJSON(t, protocol.Session{
				ID: "sess-live", ProjectID: "proj-1", Title: "Live",
				Status: protocol.SessionIdle, Unread: false, LastSeq: 8,
				CreatedAt: base, UpdatedAt: base.Add(6 * time.Second),
			}),
		})
		if ps.sessions["sess-live"].Unread {
			t.Fatal("expected unread=false after EventSessionUpdated")
		}
	})

	t.Run("historical timeline backfill preserves authoritative read/unread state from session.list", func(t *testing.T) {
		ps := newProjectionStore()
		// Seed from session.list: old already-read session at LastSeq=500 with Unread=false,
		// and another persisted unread session at LastSeq=600 with Unread=true.
		ps.sessions["sess-old-read"] = protocol.Session{
			ID: "sess-old-read", ProjectID: "proj-1", HostID: "host-local",
			Title: "Renamed Historical Session", Status: protocol.SessionIdle,
			Unread: false, Muted: true, LastSeq: 500, CreatedAt: base, UpdatedAt: base.Add(time.Minute),
		}
		ps.sessions["sess-persisted-unread"] = protocol.Session{
			ID: "sess-persisted-unread", ProjectID: "proj-1", HostID: "host-local",
			Title: "Persisted Unread", Status: protocol.SessionIdle,
			Unread: true, LastSeq: 600, CreatedAt: base, UpdatedAt: base.Add(2 * time.Minute),
		}

		// Replay older events <= 500 for sess-old-read (including SessionCreated + TurnCompleted).
		ps.applySessionHistoryEvents("host-local", "sess-old-read", []protocol.EventEnvelope{
			{
				Seq: 10, SessionSeq: 1, SessionID: "sess-old-read", Timestamp: base,
				Type: protocol.EventSessionCreated,
				Payload: mustUnreadJSON(t, protocol.Session{
					ID: "sess-old-read", ProjectID: "proj-1", Title: "Initial Title",
					Status: protocol.SessionIdle, Unread: false, Muted: false, CreatedAt: base, UpdatedAt: base,
				}),
			},
			{
				Seq: 20, SessionSeq: 2, SessionID: "sess-old-read", TurnID: "t1", Timestamp: base.Add(10 * time.Second),
				Type:    protocol.EventTurnStarted,
				Payload: mustUnreadJSON(t, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "old prompt"}),
			},
			{
				Seq: 500, SessionSeq: 3, SessionID: "sess-old-read", TurnID: "t1", Timestamp: base.Add(time.Minute),
				Type:    protocol.EventTurnCompleted,
				Payload: mustUnreadJSON(t, protocol.TurnCompletedPayload{TurnID: "t1", StopReason: "end_turn"}),
			},
		})
		gotOld := ps.sessions["sess-old-read"]
		if gotOld.Unread {
			t.Fatal("historical backfill must NOT mark already-read session unread")
		}
		if !gotOld.Muted || gotOld.Title != "Renamed Historical Session" || gotOld.LastSeq != 500 {
			t.Fatalf("historical backfill clobbered authoritative session metadata: %+v", gotOld)
		}

		// Replay older events <= 600 for sess-persisted-unread -> must keep Unread=true!
		ps.applySessionHistoryEvents("host-local", "sess-persisted-unread", []protocol.EventEnvelope{
			{
				Seq: 510, SessionSeq: 1, SessionID: "sess-persisted-unread", Timestamp: base,
				Type: protocol.EventSessionCreated,
				Payload: mustUnreadJSON(t, protocol.Session{
					ID: "sess-persisted-unread", ProjectID: "proj-1", Title: "Persisted Unread",
					Status: protocol.SessionIdle, Unread: false, CreatedAt: base, UpdatedAt: base,
				}),
			},
			{
				Seq: 520, SessionSeq: 2, SessionID: "sess-persisted-unread", TurnID: "t1", Timestamp: base.Add(time.Minute),
				Type:    protocol.EventTurnStarted,
				Payload: mustUnreadJSON(t, protocol.TurnStartedPayload{TurnID: "t1", Prompt: "work"}),
			},
		})
		if !ps.sessions["sess-persisted-unread"].Unread {
			t.Fatal("historical backfill must NOT wipe persisted Unread=true")
		}

		// A brand-new completion beyond LastSeq (seq=501 > 500) MUST mark sess-old-read unread.
		ps.applySessionHistoryEvents("host-local", "sess-old-read", []protocol.EventEnvelope{
			{
				Seq: 501, SessionSeq: 4, SessionID: "sess-old-read", TurnID: "t2", Timestamp: base.Add(3 * time.Minute),
				Type:    protocol.EventTurnCompleted,
				Payload: mustUnreadJSON(t, protocol.TurnCompletedPayload{TurnID: "t2", StopReason: "end_turn"}),
			},
		})
		if !ps.sessions["sess-old-read"].Unread {
			t.Fatal("newer TurnCompleted beyond authoritative LastSeq must mark session unread")
		}
	})
}
