package daemon_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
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

	wsDir := t.TempDir()
	var proj protocol.Project
	if err := cli.Call(ctx, protocol.MethodProjectOpen, daemon.ProjectOpenParams{
		Path: wsDir,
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
	jpegBytes := []byte(strings.Repeat("\xff\xd8\xff\xe0JPEGDATA", 200))
	pngBytes := []byte(strings.Repeat("\x89PNGDATA", 200))
	rawB64JPEG := base64.StdEncoding.EncodeToString(jpegBytes)
	dataURIPNG := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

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

	// 2. Persisted EventTurnStarted in SQLite MUST strip both base64 blobs, preserve filenames,
	//    and rewrite Paths to staged .skein/inbox/ paths readable verbatim via workspace.read_file.
	rep, err := srv.Store().ReplayEvents(ctx, protocol.ReplayEventsParams{SessionID: sess.ID, Limit: 50})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	var (
		sawTurnStarted bool
		startedPayload protocol.TurnStartedPayload
	)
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
		if err := json.Unmarshal(ev.Payload, &startedPayload); err != nil {
			t.Fatalf("unmarshal EventTurnStarted: %v", err)
		}
	}
	if !sawTurnStarted {
		t.Fatal("did not find persisted EventTurnStarted")
	}
	if len(startedPayload.Attachments) != 2 {
		t.Fatalf("expected 2 persisted attachments, got %d: %+v", len(startedPayload.Attachments), startedPayload.Attachments)
	}

	wantBySuffix := map[string][]byte{
		"_1000006830.jpg": jpegBytes,
		"_screen.png":     pngBytes,
	}
	for _, att := range startedPayload.Attachments {
		if !strings.HasPrefix(att.Path, ".skein/inbox/") {
			t.Fatalf("expected staged .skein/inbox/ path, got %q", att.Path)
		}
		if att.Content != "" {
			t.Fatalf("expected empty Content in persisted attachment %q, got len=%d", att.Path, len(att.Content))
		}
		var expectedBytes []byte
		for suffix, want := range wantBySuffix {
			if strings.HasSuffix(att.Path, suffix) {
				expectedBytes = want
				break
			}
		}
		if expectedBytes == nil {
			t.Fatalf("unexpected staged attachment path %q", att.Path)
		}

		var readRes protocol.WorkspaceReadFileResult
		if err := cli.Call(ctx, protocol.MethodWorkspaceReadFile, protocol.WorkspaceReadFileParams{
			ProjectID: proj.ID,
			Path:      att.Path,
		}, &readRes); err != nil {
			t.Fatalf("workspace.read_file(%q): %v", att.Path, err)
		}
		gotBytes, err := base64.StdEncoding.DecodeString(readRes.DataBase64)
		if err != nil {
			t.Fatalf("decode read_file base64 for %q: %v", att.Path, err)
		}
		if !bytes.Equal(gotBytes, expectedBytes) {
			t.Fatalf("workspace.read_file(%q) bytes mismatch: got %d bytes, want %d bytes", att.Path, len(gotBytes), len(expectedBytes))
		}
	}

	// 3. SendTurn with an image attachment MUST also preserve full harness input and stage once.
	sendPNGBytes := []byte(strings.Repeat("\x89PNGSEND", 128))
	sendDataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(sendPNGBytes)
	var sendRes protocol.SendTurnResult
	if err := cli.Call(ctx, protocol.MethodTurnSend, protocol.SendTurnParams{
		SessionID: sess.ID,
		Prompt:    "send follow-up image",
		Attachments: []protocol.ContextAttachment{
			{Kind: protocol.ContextAttachmentFile, Path: "followup.png", Content: sendDataURI},
		},
	}, &sendRes); err != nil {
		t.Fatalf("turn.send: %v", err)
	}
	waitForTurnCompletedEvent(t, ctx, srv, sess.ID, sendRes.TurnID)

	reqs = drv.HandleForSession(sess.ID).TurnRequests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 harness TurnRequests after turn.send, got %d", len(reqs))
	}
	foundSendHarnessImg := false
	for _, att := range reqs[1].Attachments {
		if att.Path == "followup.png" && att.Content == sendDataURI {
			foundSendHarnessImg = true
			break
		}
	}
	if !foundSendHarnessImg {
		t.Fatalf("turn.send harness TurnRequest did not preserve intact followup.png data URI: %+v", reqs[1].Attachments)
	}

	// Ensure followup.png was staged exactly once (no double-staging in .skein/inbox/).
	inboxEntries, err := os.ReadDir(filepath.Join(wsDir, ".skein", "inbox"))
	if err != nil {
		t.Fatalf("ReadDir .skein/inbox: %v", err)
	}
	followupCount := 0
	for _, entry := range inboxEntries {
		if strings.Contains(entry.Name(), "followup.png") {
			followupCount++
		}
	}
	if followupCount != 1 {
		t.Fatalf("expected followup.png staged exactly once in .skein/inbox/, found %d", followupCount)
	}
}
