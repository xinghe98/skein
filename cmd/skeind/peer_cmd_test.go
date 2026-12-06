package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/peercli"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSkeindPeerSubcommandDispatchAndZeroDaemonStartup(t *testing.T) {
	const token = "skp_cmd_test_token"

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		if transport.ExtractBearerToken(r) != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		stream := transport.NewWSStream(conn, protocol.TransportLocal, nil)
		defer func() { _ = stream.Close() }()

		for {
			raw, err := stream.ReadFrame(r.Context())
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil {
				return
			}
			switch req.Method {
			case protocol.MethodAuthHandshake:
				resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
					HostID:        "local",
					HostName:      "mock",
					DaemonVersion: daemonVersion,
					SchemaVersion: protocol.SchemaVersion,
					ZeroTelemetry: true,
				})
				b, _ := json.Marshal(resp)
				_ = stream.WriteFrame(r.Context(), b)

			case protocol.MethodPeerList:
				resp, _ := protocol.NewResponse(*req.ID, protocol.PeerListResult{
					ProjectID: "proj-cmd",
					Peers: []protocol.PeerPresence{
						{SessionID: "sess-2", ProjectID: "proj-cmd", Harness: protocol.HarnessOMP, Status: protocol.SessionIdle},
					},
					Policy: protocol.DefaultPeerPolicy(),
				})
				b, _ := json.Marshal(resp)
				_ = stream.WriteFrame(r.Context(), b)
			}
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Point SKEIN_HOME at a fresh directory and verify `skeind peer` never creates state.db or daemon.json.
	skeinHome := filepath.Join(t.TempDir(), "unused-home")
	credPath := filepath.Join(t.TempDir(), "peer-cred.json")
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	credPayload, _ := json.Marshal(peercli.Credentials{
		Addr:      srv.URL,
		WSURL:     wsURL,
		Token:     token,
		SessionID: "sess-1",
		ProjectID: "proj-cmd",
	})
	if err := os.WriteFile(credPath, credPayload, 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := runPeerCLIWithIO(context.Background(), []string{"list", "--json"}, &stdout, &stderr, func(k string) (string, bool) {
		switch k {
		case "SKEIN_HOME":
			return skeinHome, true
		case peercli.EnvCredFile:
			return credPath, true
		default:
			return "", false
		}
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("runPeerCLIWithIO failed: code=%d stderr=%q", code, stderr.String())
	}

	var res protocol.PeerListResult
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal peer list JSON: %v (out=%q)", err, stdout.String())
	}
	if res.ProjectID != "proj-cmd" || len(res.Peers) != 1 || res.Peers[0].SessionID != "sess-2" {
		t.Fatalf("unexpected peer list result: %+v", res)
	}

	// Zero daemon startup invariant: SKEIN_HOME must not have been initialized.
	if _, err := os.Stat(filepath.Join(skeinHome, "state.db")); !os.IsNotExist(err) {
		t.Fatalf("skeind peer must not initialize state.db, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(skeinHome, config.DaemonEndpointFileName)); !os.IsNotExist(err) {
		t.Fatalf("skeind peer must not write daemon.json, stat err=%v", err)
	}
}
