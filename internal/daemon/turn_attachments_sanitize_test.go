package daemon_test

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDaemonStripsInlineBase64ImagesFromPersistedTurnEventsWhilePreservingHarnessInput(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	drv := newPeerTestDriver(protocol.HarnessCodex, true)
	srv, _ := startTestServer(t, daemon.Config{
		Drivers: []adapter.Driver{drv},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())

	var proj protocol.Project
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: t.TempDir(),
	}, &proj); err != nil {
		t.Fatalf("project.open: %v", err)
	}

	var sess protocol.Session
	if err := cli.Call(ctx, protocol.MethodSessionCreate, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Image Strip Test",
		Harness:   protocol.HarnessCodex,
	}, &sess); err != nil {
		t.Fatalf("session.create: %v", err)
	}

	// Simulate both a raw base64 mobile camera JPEG (no data: prefix, matching real state.db)
	// and a data:image/png;base64,... URI.
	rawB64JPEG := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\xff\xd8\xff\xe0JPEGDATA", 200)))
	dataURIPNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\x89PNGDATA", 200)))

	var turnRes daemon.StartTurnRPCResult
	if err := cli.Call(ctx, protocol.MethodTurnStart, daemon.StartTurnRPCParams{
		StartTurnParams: protocol.StartTurnParams{
			SessionID: sess.ID,
			Prompt:    "inspect screenshots",
			Attachments: []protocol.ContextAttachment{
				{Kind: protocol.ContextAttachmentFile, Path: "1000006830.jpg", Content: rawB64JPEG},
				{Kind: protocol.ContextAttachmentFile, Path: "screen.png", Content: dataURIPNG},
			},
		},
	}, &turnRes); err != nil {
		t.Fatalf("turn.start: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, turnRes.TurnID)

	// 1. Harness MUST still receive the full inline base64 payloads so multimodal models see the images
	// (orchestrator may prepend ambient peer_awareness / memory attachments before user file attachments).
	reqs := drv.HandleForSession(sess.ID).TurnRequests()
	if len(reqs) != 1 {
		t.Fatalf("expected 1 harness TurnRequest, got %d", len(reqs))
	}
	byPath := make(map[string]string, len(reqs[0].Attachments))
	for _, att := range reqs[0].Attachments {
		if att.Path != "" {
			byPath[att.Path] = att.Content
		}
	}
	if byPath["1000006830.jpg"] != rawB64JPEG || byPath["screen.png"] != dataURIPNG {
		t.Fatalf("harness attachments must keep intact image content, got jpgLen=%d pngLen=%d (want %d, %d)",
			len(byPath["1000006830.jpg"]), len(byPath["screen.png"]), len(rawB64JPEG), len(dataURIPNG))
	}

	// 2. Persisted EventTurnStarted in SQLite MUST strip both base64 blobs while keeping filenames.
	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID, Limit: 50})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	var sawTurnStarted bool
	for _, ev := range rep.Events {
		if ev.Type != protocol.EventTurnStarted {
			continue
		}
		sawTurnStarted = true
		body := string(ev.Payload)
		if strings.Contains(body, rawB64JPEG[:64]) || strings.Contains(body, "data:image/png;base64,") {
			t.Fatalf("persisted EventTurnStarted leaked raw base64 image payload (len=%d)", len(body))
		}
		if !strings.Contains(body, "1000006830.jpg") || !strings.Contains(body, "screen.png") {
			t.Fatalf("persisted EventTurnStarted must keep attachment filenames: %s", body)
		}
	}
	if !sawTurnStarted {
		t.Fatal("did not find persisted EventTurnStarted")
	}
}
