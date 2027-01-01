// Package apns implements a zero-dependency HTTP/2 Apple Push Notification
// service (APNs) provider client using Apple token-based (.p8 ES256 JWT)
// authentication.
//
// It implements relaybridge.PushSender so skeind can deliver iOS alerts and
// ActivityKit Live Activity updates directly to Apple APNs without requiring an
// intermediate push-capable relay.
package apns

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/transport/relaybridge"
)

const (
	// DefaultProductionURL is Apple's production APNs HTTP/2 endpoint.
	DefaultProductionURL = "https://api.push.apple.com"
	// DefaultSandboxURL is Apple's development/sandbox APNs HTTP/2 endpoint.
	DefaultSandboxURL = "https://api.sandbox.push.apple.com"

	liveActivityTopicSuffix = ".push-type.liveactivity"
	defaultHTTPTimeout      = 15 * time.Second
	jwtRefreshTTL           = 45 * time.Minute
	maxResponseBodyBytes    = 8 * 1024
	maxConcurrentRequests   = 4
)

// Config configures a direct Apple APNs provider client.
type Config struct {
	// KeyPath is the path to an Apple APNs AuthKey_*.p8 PKCS#8 ES256 private key.
	// Leading "~/" is expanded against the current user's home directory.
	KeyPath string
	// KeyPEM optionally supplies the .p8 PEM contents directly (e.g. from env or tests).
	// When non-empty, KeyPEM takes precedence over KeyPath.
	KeyPEM string
	// KeyID is the 10-character Apple APNs Key ID.
	KeyID string
	// TeamID is the 10-character Apple Developer Team ID.
	TeamID string
	// DefaultTopic is an optional fallback bundle identifier (e.g. io.github.xinghe98.skein)
	// used when a device registration does not specify a topic.
	DefaultTopic string
	// ProductionURL overrides DefaultProductionURL (primarily for tests).
	ProductionURL string
	// SandboxURL overrides DefaultSandboxURL (primarily for tests).
	SandboxURL string
	// HTTPClient overrides the default HTTP/2 client (primarily for tests).
	HTTPClient *http.Client
	// Now overrides time.Now (primarily for tests).
	Now func() time.Time
}

// Client dispatches APNs alert and Live Activity pushes directly to Apple over HTTP/2.
type Client struct {
	key          *ecdsa.PrivateKey
	keyID        string
	teamID       string
	defaultTopic string
	prodBaseURL  string
	sandBaseURL  string
	httpClient   *http.Client
	nowFn        func() time.Time

	tokenMu     sync.Mutex
	cachedToken string
	cachedAt    time.Time
}

var _ relaybridge.PushSender = (*Client)(nil)

// HasAnyConfig reports whether any APNs credential field is populated.
func (c Config) HasAnyConfig() bool {
	return strings.TrimSpace(c.KeyPath) != "" ||
		strings.TrimSpace(c.KeyPEM) != "" ||
		strings.TrimSpace(c.KeyID) != "" ||
		strings.TrimSpace(c.TeamID) != ""
}

// NewClient validates cfg, parses the ES256 .p8 private key, and returns a
// ready-to-use APNs HTTP/2 client.
func NewClient(cfg Config) (*Client, error) {
	keyID := strings.TrimSpace(cfg.KeyID)
	teamID := strings.TrimSpace(cfg.TeamID)
	keyPEM := strings.TrimSpace(cfg.KeyPEM)
	keyPath := strings.TrimSpace(cfg.KeyPath)

	if keyID == "" {
		return nil, errors.New("apns: key_id is required")
	}
	if teamID == "" {
		return nil, errors.New("apns: team_id is required")
	}
	if keyPEM == "" && keyPath == "" {
		return nil, errors.New("apns: key_path or key_pem is required")
	}

	var pemBytes []byte
	if keyPEM != "" {
		pemBytes = []byte(keyPEM)
	} else {
		expanded, err := expandHomePath(keyPath)
		if err != nil {
			return nil, fmt.Errorf("apns: resolve key_path: %w", err)
		}
		pemBytes, err = os.ReadFile(expanded)
		if err != nil {
			return nil, fmt.Errorf("apns: read key_path %q: %w", expanded, err)
		}
	}

	privKey, err := parseP8PrivateKey(pemBytes)
	if err != nil {
		return nil, err
	}

	prodURL := strings.TrimRight(strings.TrimSpace(cfg.ProductionURL), "/")
	if prodURL == "" {
		prodURL = DefaultProductionURL
	}
	sandURL := strings.TrimRight(strings.TrimSpace(cfg.SandboxURL), "/")
	if sandURL == "" {
		sandURL = DefaultSandboxURL
	}

	httpClient := cfg.HTTPClient
	if httpClient == nil {
		transport := &http.Transport{
			ForceAttemptHTTP2:   true,
			MaxIdleConns:        8,
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     90 * time.Second,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		}
		httpClient = &http.Client{
			Transport: transport,
			Timeout:   defaultHTTPTimeout,
		}
	}

	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	return &Client{
		key:          privKey,
		keyID:        keyID,
		teamID:       teamID,
		defaultTopic: strings.TrimSpace(cfg.DefaultTopic),
		prodBaseURL:  prodURL,
		sandBaseURL:  sandURL,
		httpClient:   httpClient,
		nowFn:        nowFn,
	}, nil
}

// SendPush implements relaybridge.PushSender for APNs notifications.
// Results are returned in the exact order of notifications.
func (c *Client) SendPush(ctx context.Context, notifications []relaybridge.PushNotification) ([]relaybridge.PushResult, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(notifications) == 0 {
		return []relaybridge.PushResult{}, false, nil
	}

	results := make([]relaybridge.PushResult, len(notifications))
	if len(notifications) == 1 {
		results[0] = c.sendOne(ctx, notifications[0])
		return results, false, nil
	}

	sem := make(chan struct{}, maxConcurrentRequests)
	var wg sync.WaitGroup
	for i, notif := range notifications {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, n relaybridge.PushNotification) {
			defer func() {
				<-sem
				wg.Done()
			}()
			results[idx] = c.sendOne(ctx, n)
		}(i, notif)
	}
	wg.Wait()
	return results, false, nil
}

func (c *Client) sendOne(ctx context.Context, notif relaybridge.PushNotification) relaybridge.PushResult {
	token := strings.TrimSpace(notif.Token)
	if token == "" {
		return relaybridge.PushResult{
			Token:  token,
			Status: http.StatusBadRequest,
			Reason: "MissingDeviceToken",
		}
	}

	platform := strings.ToLower(strings.TrimSpace(notif.Platform))
	if platform != "" && platform != "apns" {
		return relaybridge.PushResult{
			Token:  token,
			Status: http.StatusBadRequest,
			Reason: fmt.Sprintf("UnsupportedPlatform:%s", platform),
		}
	}

	pushType := strings.ToLower(strings.TrimSpace(notif.PushType))
	if pushType == "" {
		pushType = "alert"
	}

	topic := resolveTopic(notif.Topic, c.defaultTopic, pushType)
	if topic == "" {
		return relaybridge.PushResult{
			Token:  token,
			Status: http.StatusBadRequest,
			Reason: "MissingTopic",
		}
	}

	payloadBytes, err := json.Marshal(notif.Payload)
	if err != nil {
		return relaybridge.PushResult{
			Token:  token,
			Status: http.StatusBadRequest,
			Reason: fmt.Sprintf("InvalidPayload:%v", err),
		}
	}

	res := c.doHTTPRequest(ctx, notif, token, pushType, topic, payloadBytes, false)
	if res.Status == http.StatusForbidden && strings.EqualFold(res.Reason, "ExpiredProviderToken") {
		res = c.doHTTPRequest(ctx, notif, token, pushType, topic, payloadBytes, true)
	}
	return res
}

func (c *Client) doHTTPRequest(
	ctx context.Context,
	notif relaybridge.PushNotification,
	token string,
	pushType string,
	topic string,
	payloadBytes []byte,
	forceNewJWT bool,
) relaybridge.PushResult {
	jwtToken, err := c.providerToken(forceNewJWT)
	if err != nil {
		return relaybridge.PushResult{
			Token:  token,
			Status: 0,
			Reason: fmt.Sprintf("ProviderTokenError:%v", err),
		}
	}

	baseURL := c.prodBaseURL
	if strings.EqualFold(strings.TrimSpace(notif.Environment), "sandbox") {
		baseURL = c.sandBaseURL
	}
	endpoint := baseURL + "/3/device/" + url.PathEscape(token)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
	if err != nil {
		return relaybridge.PushResult{
			Token:  token,
			Status: 0,
			Reason: err.Error(),
		}
	}
	req.Header.Set("authorization", "bearer "+jwtToken)
	req.Header.Set("apns-push-type", pushType)
	req.Header.Set("apns-topic", topic)
	req.Header.Set("content-type", "application/json")

	priority := notif.Priority
	if priority <= 0 {
		if pushType == "background" {
			priority = 5
		} else {
			priority = 10
		}
	}
	req.Header.Set("apns-priority", strconv.Itoa(priority))
	if cid := strings.TrimSpace(notif.CollapseID); cid != "" {
		req.Header.Set("apns-collapse-id", cid)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return relaybridge.PushResult{
			Token:  token,
			Status: 0,
			Reason: err.Error(),
		}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return relaybridge.PushResult{
			Token:  token,
			Status: resp.StatusCode,
		}
	}

	reason := parseAPNSErrorReason(body)
	if reason == "" {
		reason = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return relaybridge.PushResult{
		Token:  token,
		Status: resp.StatusCode,
		Reason: reason,
	}
}

func (c *Client) providerToken(forceRefresh bool) (string, error) {
	now := c.nowFn().UTC()

	c.tokenMu.Lock()
	defer c.tokenMu.Unlock()

	if !forceRefresh && c.cachedToken != "" && now.Sub(c.cachedAt) < jwtRefreshTTL {
		return c.cachedToken, nil
	}

	signed, err := signES256JWT(c.key, c.keyID, c.teamID, now)
	if err != nil {
		return "", err
	}
	c.cachedToken = signed
	c.cachedAt = now
	return signed, nil
}

func signES256JWT(key *ecdsa.PrivateKey, keyID, teamID string, issuedAt time.Time) (string, error) {
	headerJSON, err := json.Marshal(struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}{
		Alg: "ES256",
		Kid: keyID,
	})
	if err != nil {
		return "", fmt.Errorf("apns: marshal jwt header: %w", err)
	}
	claimsJSON, err := json.Marshal(struct {
		Iss string `json:"iss"`
		Iat int64  `json:"iat"`
	}{
		Iss: teamID,
		Iat: issuedAt.Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("apns: marshal jwt claims: %w", err)
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))

	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", fmt.Errorf("apns: sign jwt: %w", err)
	}

	// JWS ES256 requires fixed-width 64-byte raw signature: r (32B) || s (32B).
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])

	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func parseP8PrivateKey(pemBytes []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("apns: invalid PEM private key (expected .p8 PKCS#8 ECDSA key)")
	}

	var parsed any
	var err error
	if block.Type == "EC PRIVATE KEY" {
		parsed, err = x509.ParseECPrivateKey(block.Bytes)
	} else {
		parsed, err = x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			if ecKey, ecErr := x509.ParseECPrivateKey(block.Bytes); ecErr == nil {
				parsed = ecKey
				err = nil
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("apns: parse private key: %w", err)
	}

	ecKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("apns: private key must be an ECDSA key")
	}
	if ecKey.Curve != elliptic.P256() {
		return nil, errors.New("apns: private key must use P-256 curve (ES256)")
	}
	return ecKey, nil
}

func resolveTopic(notifTopic, defaultTopic, pushType string) string {
	topic := strings.TrimSpace(notifTopic)
	if topic == "" {
		topic = strings.TrimSpace(defaultTopic)
	}
	if topic == "" {
		return ""
	}
	if pushType == "liveactivity" && !strings.HasSuffix(topic, liveActivityTopicSuffix) {
		return topic + liveActivityTopicSuffix
	}
	return topic
}

func parseAPNSErrorReason(body []byte) string {
	var parsed struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && strings.TrimSpace(parsed.Reason) != "" {
		return strings.TrimSpace(parsed.Reason)
	}
	return strings.TrimSpace(string(body))
}

func expandHomePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if trimmed == "~" {
			return home, nil
		}
		return filepath.Join(home, trimmed[2:]), nil
	}
	return filepath.Clean(trimmed), nil
}
