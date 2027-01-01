package apns

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/transport/relaybridge"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func generateTestP8Key(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate p256 key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal pkcs8: %v", err)
	}
	pemBlock := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: der,
	})
	return key, string(pemBlock)
}

func verifyES256JWT(t *testing.T, token string, pub *ecdsa.PublicKey, wantKeyID, wantTeamID string) {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("jwt parts = %d, want 3", len(parts))
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode header: %v", err)
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		t.Fatalf("unmarshal header: %v", err)
	}
	if hdr.Alg != "ES256" || hdr.Kid != wantKeyID {
		t.Fatalf("unexpected jwt header: %+v", hdr)
	}

	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode claims: %v", err)
	}
	var claims struct {
		Iss string `json:"iss"`
		Iat int64  `json:"iat"`
	}
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		t.Fatalf("unmarshal claims: %v", err)
	}
	if claims.Iss != wantTeamID || claims.Iat <= 0 {
		t.Fatalf("unexpected jwt claims: %+v", claims)
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	if len(sigBytes) != 64 {
		t.Fatalf("raw ES256 sig len = %d, want 64", len(sigBytes))
	}
	r := new(big.Int).SetBytes(sigBytes[:32])
	s := new(big.Int).SetBytes(sigBytes[32:])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, digest[:], r, s) {
		t.Fatalf("ECDSA signature verification failed")
	}
}

func TestClientSendPushAlertLiveActivityAndErrors(t *testing.T) {
	privKey, keyPEM := generateTestP8Key(t)

	tmpDir := t.TempDir()
	keyFile := filepath.Join(tmpDir, "AuthKey_TESTKEY123.p8")
	if err := os.WriteFile(keyFile, []byte(keyPEM), 0o600); err != nil {
		t.Fatalf("write p8 file: %v", err)
	}

	type capturedReq struct {
		env        string
		path       string
		auth       string
		pushType   string
		topic      string
		priority   string
		collapseID string
		body       string
	}
	var (
		mu       sync.Mutex
		captured []capturedReq
	)

	httpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rawBody, _ := io.ReadAll(r.Body)
			env := "production"
			if strings.Contains(r.URL.Host, "sandbox") {
				env = "sandbox"
			}
			mu.Lock()
			captured = append(captured, capturedReq{
				env:        env,
				path:       r.URL.Path,
				auth:       r.Header.Get("authorization"),
				pushType:   r.Header.Get("apns-push-type"),
				topic:      r.Header.Get("apns-topic"),
				priority:   r.Header.Get("apns-priority"),
				collapseID: r.Header.Get("apns-collapse-id"),
				body:       string(rawBody),
			})
			mu.Unlock()

			switch {
			case strings.HasSuffix(r.URL.Path, "/dead-token"):
				return &http.Response{
					StatusCode: http.StatusGone,
					Body:       io.NopCloser(strings.NewReader(`{"reason":"Unregistered","timestamp":1700000000}`)),
					Header:     make(http.Header),
				}, nil
			case strings.HasSuffix(r.URL.Path, "/bad-token"):
				return &http.Response{
					StatusCode: http.StatusBadRequest,
					Body:       io.NopCloser(strings.NewReader(`{"reason":"BadDeviceToken"}`)),
					Header:     make(http.Header),
				}, nil
			default:
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(strings.NewReader("")),
					Header:     make(http.Header),
				}, nil
			}
		}),
		Timeout: 5 * time.Second,
	}

	nowVal := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	client, err := NewClient(Config{
		KeyPath:       keyFile,
		KeyID:         "KEY1234567",
		TeamID:        "TEAM123456",
		DefaultTopic:  "io.github.xinghe98.skein",
		ProductionURL: "https://apns-prod.test",
		SandboxURL:    "https://apns-sandbox.test",
		HTTPClient:    httpClient,
		Now:           func() time.Time { return nowVal },
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	results, unsupported, err := client.SendPush(context.Background(), []relaybridge.PushNotification{
		{
			Platform:    "apns",
			Token:       "prod-alert-tok",
			Environment: "production",
			PushType:    "alert",
			CollapseID:  "skein-done-s1",
			Priority:    10,
			Payload:     map[string]any{"aps": map[string]any{"alert": "done"}},
		},
		{
			Platform:    "apns",
			Token:       "sand-la-tok",
			Environment: "sandbox",
			PushType:    "liveactivity",
			Topic:       "io.github.xinghe98.skein",
			Priority:    10,
			Payload:     map[string]any{"aps": map[string]any{"event": "update"}},
		},
		{
			Platform:    "apns",
			Token:       "dead-token",
			Environment: "production",
			PushType:    "alert",
			Payload:     map[string]any{"aps": map[string]any{}},
		},
		{
			Platform:    "apns",
			Token:       "bad-token",
			Environment: "sandbox",
			PushType:    "alert",
			Payload:     map[string]any{"aps": map[string]any{}},
		},
	})
	if err != nil {
		t.Fatalf("SendPush: %v", err)
	}
	if unsupported {
		t.Fatalf("expected unsupported=false")
	}
	if len(results) != 4 {
		t.Fatalf("results len = %d, want 4", len(results))
	}
	if results[0].Status != 200 || results[0].Token != "prod-alert-tok" {
		t.Fatalf("result[0] = %+v, want 200", results[0])
	}
	if results[1].Status != 200 || results[1].Token != "sand-la-tok" {
		t.Fatalf("result[1] = %+v, want 200", results[1])
	}
	if results[2].Status != 410 || results[2].Reason != "Unregistered" {
		t.Fatalf("result[2] = %+v, want 410 Unregistered", results[2])
	}
	if results[3].Status != 400 || results[3].Reason != "BadDeviceToken" {
		t.Fatalf("result[3] = %+v, want 400 BadDeviceToken", results[3])
	}

	mu.Lock()
	defer mu.Unlock()
	if len(captured) != 4 {
		t.Fatalf("captured reqs = %d, want 4", len(captured))
	}

	var firstAuth string
	var sawProdAlert, sawSandLA bool
	for _, req := range captured {
		if !strings.HasPrefix(req.auth, "bearer ") {
			t.Fatalf("missing bearer prefix: %q", req.auth)
		}
		tok := strings.TrimPrefix(req.auth, "bearer ")
		verifyES256JWT(t, tok, &privKey.PublicKey, "KEY1234567", "TEAM123456")
		if firstAuth == "" {
			firstAuth = tok
		} else if tok != firstAuth {
			t.Fatalf("expected cached JWT reuse within 45m TTL")
		}

		if req.path == "/3/device/prod-alert-tok" {
			sawProdAlert = true
			if req.env != "production" || req.pushType != "alert" || req.topic != "io.github.xinghe98.skein" || req.collapseID != "skein-done-s1" {
				t.Fatalf("unexpected prod alert req: %+v", req)
			}
		}
		if req.path == "/3/device/sand-la-tok" {
			sawSandLA = true
			if req.env != "sandbox" || req.pushType != "liveactivity" || req.topic != "io.github.xinghe98.skein.push-type.liveactivity" {
				t.Fatalf("unexpected sandbox liveactivity req: %+v", req)
			}
		}
	}
	if !sawProdAlert || !sawSandLA {
		t.Fatalf("missing expected requests: prodAlert=%v sandLA=%v", sawProdAlert, sawSandLA)
	}
}

func TestClientRetriesExpiredProviderToken(t *testing.T) {
	_, keyPEM := generateTestP8Key(t)

	var attempts atomic.Int32
	httpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if attempts.Add(1) == 1 {
				return &http.Response{
					StatusCode: http.StatusForbidden,
					Body:       io.NopCloser(strings.NewReader(`{"reason":"ExpiredProviderToken"}`)),
					Header:     make(http.Header),
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader("")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	client, err := NewClient(Config{
		KeyPEM:        keyPEM,
		KeyID:         "KEYRETRY01",
		TeamID:        "TEAMRETRY1",
		DefaultTopic:  "io.github.xinghe98.skein",
		ProductionURL: "https://apns-prod.test",
		HTTPClient:    httpClient,
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	results, _, err := client.SendPush(context.Background(), []relaybridge.PushNotification{
		{
			Platform: "apns",
			Token:    "retry-tok",
			PushType: "alert",
			Payload:  map[string]any{"aps": map[string]any{}},
		},
	})
	if err != nil {
		t.Fatalf("SendPush: %v", err)
	}
	if len(results) != 1 || results[0].Status != 200 {
		t.Fatalf("unexpected results after retry: %+v", results)
	}
	if attempts.Load() != 2 {
		t.Fatalf("attempts = %d, want 2", attempts.Load())
	}
}

func TestNewClientValidation(t *testing.T) {
	_, keyPEM := generateTestP8Key(t)

	if _, err := NewClient(Config{KeyPEM: keyPEM, TeamID: "TEAM1"}); err == nil {
		t.Fatal("expected error for missing key_id")
	}
	if _, err := NewClient(Config{KeyPEM: keyPEM, KeyID: "KEY1"}); err == nil {
		t.Fatal("expected error for missing team_id")
	}
	if _, err := NewClient(Config{KeyID: "KEY1", TeamID: "TEAM1"}); err == nil {
		t.Fatal("expected error for missing key")
	}
	if _, err := NewClient(Config{KeyPEM: "not-a-pem", KeyID: "KEY1", TeamID: "TEAM1"}); err == nil {
		t.Fatal("expected error for invalid PEM")
	}
}
