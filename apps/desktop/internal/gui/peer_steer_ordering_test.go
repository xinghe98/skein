package gui_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/pkg/protocol"
)

func indexInTexts(texts []string, needle string) int {
	for i, txt := range texts {
		if strings.Contains(txt, needle) {
			return i
		}
	}
	return -1
}

func TestDesktopTimeline_SteeredBubbleAndPeerOverlapStayAboveFinalAssistantReply(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-steer-order-1"

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	mock.timelines[sid] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload: mustMarshal(protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "Optimize VPN reconnect",
				Harness: protocol.HarnessAntigravity,
			}),
		},
		{
			Seq:       2,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageDelta,
			Timestamp: baseTS.Add(2 * time.Second),
			Payload: mustMarshal(protocol.MessageDeltaPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Delta:     "PRE_STEER_STEP_ALPHA",
			}),
		},
		{
			Seq:       3,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(3 * time.Second),
			Payload: mustMarshal(protocol.MessageCompletedPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Content:   "PRE_STEER_STEP_ALPHA",
			}),
		},
		{
			Seq:       4,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnSteered,
			Timestamp: baseTS.Add(8 * time.Second),
			Payload: mustMarshal(protocol.TurnSteeredPayload{
				TurnID:      turnID,
				Instruction: "HUMAN_STEER_KEEP_OTHER_FEATURES",
			}),
		},
		{
			Seq:       5,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnSteered,
			Timestamp: baseTS.Add(9 * time.Second),
			Payload: mustMarshal(protocol.TurnSteeredPayload{
				TurnID:      turnID,
				Instruction: "[skein peer overlap] PEER_OVERLAP_APP_GO touched by sess-alpha",
			}),
		},
		// Post-steer final answer colliding on turn-1-msg-1 (historical ACP replay):
		{
			Seq:       6,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageDelta,
			Timestamp: baseTS.Add(15 * time.Second),
			Payload: mustMarshal(protocol.MessageDeltaPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Delta:     "POST_STEER_FINAL_SUMMARY_OMEGA",
			}),
		},
		{
			Seq:       7,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(16 * time.Second),
			Payload: mustMarshal(protocol.MessageCompletedPayload{
				MessageID: "turn-1-msg-1",
				Role:      protocol.RoleAssistant,
				Content:   "POST_STEER_FINAL_SUMMARY_OMEGA",
			}),
		},
		{
			Seq:       8,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnCompleted,
			Timestamp: baseTS.Add(17 * time.Second),
			Payload: mustMarshal(protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "end_turn",
			}),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	// Tall viewport so every timeline row renders without virtualized clipping.
	tt := ui.NewTester(app.View, 1380, 1400)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	texts := tt.Texts()
	idxPre := indexInTexts(texts, "PRE_STEER_STEP_ALPHA")
	idxSteer := indexInTexts(texts, "HUMAN_STEER_KEEP_OTHER_FEATURES")
	idxOverlap := indexInTexts(texts, "PEER_OVERLAP_APP_GO")
	idxFinal := indexInTexts(texts, "POST_STEER_FINAL_SUMMARY_OMEGA")
	if idxPre < 0 || idxSteer < 0 || idxOverlap < 0 || idxFinal < 0 {
		t.Fatalf("expected all 4 timeline items rendered; idx=(pre=%d steer=%d overlap=%d final=%d) texts=%v",
			idxPre, idxSteer, idxOverlap, idxFinal, texts)
	}
	if !(idxPre < idxSteer && idxSteer < idxOverlap && idxOverlap < idxFinal) {
		t.Fatalf("expected PreSteer(%d) < SteeredBubble(%d) < OverlapPeerCard(%d) < FinalAssistantReply(%d); texts=%v",
			idxPre, idxSteer, idxOverlap, idxFinal, texts)
	}
}

func TestDesktopTimeline_MidStreamPeerCardStaysAboveFinalCompletedReply(t *testing.T) {
	mock := newPeerMockDaemon("host-local")
	baseTS := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	sid := "sess-beta"
	turnID := "turn-midstream-peer-1"

	mustMarshal := func(v any) json.RawMessage {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("json.Marshal: %v", err)
		}
		return b
	}

	midPeer := protocol.PeerMessage{
		ID:            "pmsg-midstream-desktop",
		ProjectID:     "proj-peer",
		FromSessionID: "sess-alpha",
		FromTitle:     "Alpha Router Refactor",
		FromHarness:   protocol.HarnessCodex,
		FromBranch:    "feat/alpha",
		ToSessionID:   sid,
		ToTitle:       "Beta Handler Tests",
		Kind:          protocol.PeerMsgInfo,
		Body:          "MID_STREAM_PEER_NOTE",
		DeliveredSeq:  3,
		CreatedAt:     baseTS.Add(10 * time.Second),
	}
	mock.peerMessages = []protocol.PeerMessage{midPeer}
	mock.timelines[sid] = []protocol.EventEnvelope{
		{
			Seq:       1,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnStarted,
			Timestamp: baseTS,
			Payload: mustMarshal(protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  "Generate full report",
				Harness: protocol.HarnessAntigravity,
			}),
		},
		{
			Seq:       2,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageDelta,
			Timestamp: baseTS.Add(2 * time.Second),
			Payload: mustMarshal(protocol.MessageDeltaPayload{
				MessageID: "msg-stream-1",
				Role:      protocol.RoleAssistant,
				Delta:     "Streaming start... ",
			}),
		},
		{
			Seq:       3,
			SessionID: sid,
			Type:      protocol.EventPeerMessage,
			Timestamp: baseTS.Add(10 * time.Second),
			Payload: mustMarshal(protocol.PeerMessagePayload{
				Message: midPeer,
			}),
		},
		{
			Seq:       4,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventMessageCompleted,
			Timestamp: baseTS.Add(35 * time.Second),
			Payload: mustMarshal(protocol.MessageCompletedPayload{
				MessageID: "msg-stream-1",
				Role:      protocol.RoleAssistant,
				Content:   "Streaming start... FINAL_COMPLETED_REPORT_TAIL",
			}),
		},
		{
			Seq:       5,
			SessionID: sid,
			TurnID:    turnID,
			Type:      protocol.EventTurnCompleted,
			Timestamp: baseTS.Add(36 * time.Second),
			Payload: mustMarshal(protocol.TurnCompletedPayload{
				TurnID:     turnID,
				StopReason: "end_turn",
			}),
		},
	}

	pool := connectPeerMockPool(t, mock)
	defer pool.Close()
	hydratePeerWorkspace(t, pool, "host-local")

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 1400)
	app.SyncFromPool()
	if !app.JumpToThread("host-local", sid) {
		t.Fatalf("expected JumpToThread(%s) to succeed", sid)
	}
	tt.Frame()

	texts := tt.Texts()
	idxPeer := indexInTexts(texts, "MID_STREAM_PEER_NOTE")
	idxReply := indexInTexts(texts, "FINAL_COMPLETED_REPORT_TAIL")
	if idxPeer < 0 || idxReply < 0 {
		t.Fatalf("expected peer card and final reply rendered; idx=(peer=%d reply=%d) texts=%v", idxPeer, idxReply, texts)
	}
	if idxPeer >= idxReply {
		t.Fatalf("expected mid-stream peer card (%d) above completed final assistant reply (%d); texts=%v", idxPeer, idxReply, texts)
	}
}
