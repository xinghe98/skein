package protocol_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("..", "..", "protocol", "fixtures", name)
}

func TestGoldenHandshakeFixture(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "handshake.json"))
	if err != nil {
		t.Fatalf("read handshake fixture: %v", err)
	}

	var doc struct {
		Request  protocol.Request  `json:"request"`
		Response protocol.Response `json:"response"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("unmarshal handshake fixture: %v", err)
	}

	if err := doc.Request.Validate(); err != nil {
		t.Fatalf("request validate: %v", err)
	}
	if doc.Request.ID == nil || doc.Request.ID.RawValue() != "req-handshake-1" {
		t.Fatalf("unexpected request ID: %+v", doc.Request.ID)
	}
	if doc.Request.Method != protocol.MethodAuthHandshake {
		t.Fatalf("unexpected method: %q", doc.Request.Method)
	}

	var reqParams protocol.AuthHandshakeRequest
	if err := json.Unmarshal(doc.Request.Params, &reqParams); err != nil {
		t.Fatalf("unmarshal request params: %v", err)
	}
	if reqParams.AfterSeq != 42 || reqParams.SchemaVersion != protocol.SchemaVersion {
		t.Fatalf("unexpected handshake params: %+v", reqParams)
	}

	var respResult protocol.AuthHandshakeResponse
	if err := json.Unmarshal(doc.Response.Result, &respResult); err != nil {
		t.Fatalf("unmarshal response result: %v", err)
	}
	if !respResult.ZeroTelemetry {
		t.Fatal("expected zero_telemetry = true")
	}
	if len(respResult.Harnesses) != 4 {
		t.Fatalf("expected 4 harnesses, got %d", len(respResult.Harnesses))
	}
	for _, h := range respResult.Harnesses {
		if !h.Kind.Valid() {
			t.Fatalf("invalid harness kind %q", h.Kind)
		}
	}
}

func TestGoldenEventsStreamFixture(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "events_stream.json"))
	if err != nil {
		t.Fatalf("read events_stream fixture: %v", err)
	}

	var events []protocol.EventEnvelope
	if err := json.Unmarshal(raw, &events); err != nil {
		t.Fatalf("unmarshal events_stream: %v", err)
	}
	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d", len(events))
	}

	var prevSeq uint64
	for i, ev := range events {
		if ev.Seq <= prevSeq {
			t.Fatalf("event[%d] seq %d is not strictly monotonic after %d", i, ev.Seq, prevSeq)
		}
		prevSeq = ev.Seq
	}

	var started protocol.TurnStartedPayload
	if err := json.Unmarshal(events[0].Payload, &started); err != nil {
		t.Fatalf("unmarshal turn.started payload: %v", err)
	}
	if len(started.Attachments) != 2 {
		t.Fatalf("expected 2 attachments, got %d", len(started.Attachments))
	}

	var approval protocol.ApprovalRequest
	if err := json.Unmarshal(events[3].Payload, &approval); err != nil {
		t.Fatalf("unmarshal approval.requested payload: %v", err)
	}
	if approval.Kind != protocol.ApprovalCommand || len(approval.Options) != 3 {
		t.Fatalf("unexpected approval payload: %+v", approval)
	}
}

func TestGoldenStructuredErrorFixtureAndIDRoundTrip(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "error_i18n.json"))
	if err != nil {
		t.Fatalf("read error_i18n fixture: %v", err)
	}

	var resp protocol.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("unmarshal error response: %v", err)
	}
	if resp.ID.RawValue() != int64(7) {
		t.Fatalf("expected integer id 7, got %v", resp.ID.RawValue())
	}
	if resp.Error == nil {
		t.Fatal("expected non-nil RPCError")
	}
	if resp.Error.Code != protocol.CodeFingerprintInvalid {
		t.Fatalf("expected code %d, got %d", protocol.CodeFingerprintInvalid, resp.Error.Code)
	}
	if resp.Error.ErrorCode != protocol.ErrCertFingerprintMismatch {
		t.Fatalf("expected error_code %q, got %q", protocol.ErrCertFingerprintMismatch, resp.Error.ErrorCode)
	}
	if resp.Error.Args["host_id"] != "devbox-lab" {
		t.Fatalf("expected args.host_id = devbox-lab, got %v", resp.Error.Args["host_id"])
	}

	encoded, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("re-marshal error response: %v", err)
	}
	var roundtrip protocol.Response
	if err := json.Unmarshal(encoded, &roundtrip); err != nil {
		t.Fatalf("roundtrip unmarshal: %v", err)
	}
	if roundtrip.ID.String() != resp.ID.String() || roundtrip.Error.ErrorCode != resp.Error.ErrorCode {
		t.Fatalf("roundtrip mismatch: got %+v", roundtrip)
	}
}

func TestGoldenPairingBundleFixture(t *testing.T) {
	raw, err := os.ReadFile(fixturePath(t, "pairing_bundle.json"))
	if err != nil {
		t.Fatalf("read pairing_bundle fixture: %v", err)
	}

	var bundle protocol.PairingBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatalf("unmarshal pairing_bundle: %v", err)
	}
	if bundle.SchemaVersion != protocol.SchemaVersion {
		t.Fatalf("expected schema_version %q, got %q", protocol.SchemaVersion, bundle.SchemaVersion)
	}
	if bundle.HostName != "lab-gpu-01" || bundle.OneTimeCode != "SKN-9482-7310" {
		t.Fatalf("unexpected pairing bundle fields: %+v", bundle)
	}
	if bundle.Relay == nil || bundle.Relay.RouteID != "rt_9f82b1c4d5e6a708192a3b4c" {
		t.Fatalf("expected relay fallback endpoint in pairing bundle, got %+v", bundle.Relay)
	}
}

func TestGoldenRelayEnvelopeFixtureAndTransportModes(t *testing.T) {
	for _, mode := range []protocol.TransportMode{
		protocol.TransportLocal,
		protocol.TransportSSH,
		protocol.TransportWSS,
		protocol.TransportRelay,
	} {
		if !mode.Valid() {
			t.Fatalf("expected transport mode %q to be valid", mode)
		}
	}
	if protocol.TransportMode("carrier-pigeon").Valid() {
		t.Fatal("expected unknown transport mode to be invalid")
	}

	raw, err := os.ReadFile(fixturePath(t, "relay_envelope.json"))
	if err != nil {
		t.Fatalf("read relay_envelope fixture: %v", err)
	}
	var frames []protocol.RelayEnvelope
	if err := json.Unmarshal(raw, &frames); err != nil {
		t.Fatalf("unmarshal relay_envelope: %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("expected 2 relay frames, got %d", len(frames))
	}
	if frames[0].Type != protocol.RelayFrameBind || frames[0].Role != protocol.RelayRoleHost {
		t.Fatalf("unexpected bind frame: %+v", frames[0])
	}
	if frames[1].Type != protocol.RelayFrameCiphertext || frames[1].Seq != 1 || frames[1].Ciphertext == "" {
		t.Fatalf("unexpected ciphertext frame: %+v", frames[1])
	}
}
