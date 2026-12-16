package acp

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	droidQuotaFreshTTL    = 10 * time.Minute
	droidQuotaManualFloor = 30 * time.Second
	droidQuotaTimeout     = 12 * time.Second
	droidKeyringTimeout   = 3 * time.Second

	maxDroidKeyBlobBytes  = 4096
	maxDroidAuthFileBytes = 256 * 1024
	droidJWTExpiryLeeway  = 30 // seconds

	droidDefaultAPIBase = "https://api.factory.ai"
	droidEUAPIBase      = "https://api.eu.factory.ai"
	droidBillingPath    = "/api/billing/limits"
)

var (
	errDroidKeyringUnavailable = errors.New("Droid OS keyring unavailable")
	errDroidKeyringNotFound    = errors.New("Droid encryption key not found in OS keyring")
	errDroidAuthNotFound       = errors.New("Droid auth files not found")
)

// droidQuotaTestHooks allows package-internal unit tests to inject synthetic
// keyrings, temp factory directories, httptest endpoints, HTTP clients, and clocks
// without ever touching the real user's ~/.factory or OS credential store.
type droidQuotaTestHooks struct {
	keyReader  func(ctx context.Context) ([]byte, error)
	factoryDir string
	baseURL    string
	httpClient *http.Client
	now        func() time.Time
}

var (
	droidTestHooksMu sync.RWMutex
	droidTestHooks   = make(map[*Driver]*droidQuotaTestHooks)
)

func (d *Driver) setDroidTestHooks(hooks *droidQuotaTestHooks) func() {
	droidTestHooksMu.Lock()
	if hooks == nil {
		delete(droidTestHooks, d)
	} else {
		cp := *hooks
		droidTestHooks[d] = &cp
	}
	droidTestHooksMu.Unlock()
	return func() {
		droidTestHooksMu.Lock()
		delete(droidTestHooks, d)
		droidTestHooksMu.Unlock()
	}
}

func (d *Driver) getDroidTestHooks() droidQuotaTestHooks {
	droidTestHooksMu.RLock()
	defer droidTestHooksMu.RUnlock()
	if h, ok := droidTestHooks[d]; ok && h != nil {
		return *h
	}
	return droidQuotaTestHooks{}
}

// boundedSecretBuffer captures bounded secret output from OS keyring CLIs
// (macOS security / Linux secret-tool) and zeroes its full backing array on Clear.
type boundedSecretBuffer struct {
	buf      []byte
	maxBytes int
	exceeded bool
}

func newBoundedSecretBuffer(maxBytes int) *boundedSecretBuffer {
	return &boundedSecretBuffer{
		maxBytes: maxBytes,
	}
}

func (b *boundedSecretBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.exceeded {
		return n, nil
	}
	rem := b.maxBytes - len(b.buf)
	if len(p) > rem {
		b.exceeded = true
		return n, nil
	}
	b.buf = append(b.buf, p...)
	return n, nil
}

func (b *boundedSecretBuffer) Bytes() []byte {
	return b.buf
}

func (b *boundedSecretBuffer) Exceeded() bool {
	return b.exceeded
}

func (b *boundedSecretBuffer) Clear() {
	if cap(b.buf) > 0 {
		clear(b.buf[:cap(b.buf)])
	}
	b.buf = nil
}

// droidStoredAuth holds ONLY the non-refresh fields needed for a strictly read-only
// billing limits query. `refresh_token` is intentionally omitted — Skein NEVER reads,
// retains, or sends refresh tokens to WorkOS or any OAuth endpoint.
type droidStoredAuth struct {
	AccessToken          string       `json:"access_token"`
	AccessTokenCamel     string       `json:"accessToken"`
	ActiveOrganizationID string       `json:"active_organization_id"`
	Whoami               *droidWhoami `json:"whoami"`
}

type droidWhoami struct {
	IsEnterprise    bool   `json:"isEnterprise"`
	PrincipalKind   string `json:"principalKind"`
	InferenceRegion string `json:"inferenceRegion"`
	PremBaseHostV2  string `json:"premBaseHostV2"`
}

type droidJWTClaims struct {
	MaskedEmail string
	OrgID       string
	Exp         int64
}

type droidBillingLimitsResponse struct {
	UsesTokenRateLimitsBilling *bool                 `json:"usesTokenRateLimitsBilling"`
	HasActiveSubscription      *bool                 `json:"hasActiveSubscription"`
	Limits                     *droidLimitsContainer `json:"limits"`
	OveragePreference          string                `json:"overagePreference"`
	CanManageOverage           *bool                 `json:"canManageOverage"`
	ExtraUsageBalanceCents     *float64              `json:"extraUsageBalanceCents"`
	ExtraUsageAllowed          *bool                 `json:"extraUsageAllowed"`
}

type droidLimitsContainer struct {
	Standard *droidLimitGroup `json:"standard"`
	Core     *droidLimitGroup `json:"core"`
}

type droidLimitGroup struct {
	FiveHour *droidLimitWindow `json:"fiveHour"`
	Weekly   *droidLimitWindow `json:"weekly"`
	Monthly  *droidLimitWindow `json:"monthly"`
}

type droidLimitWindow struct {
	UsedPercent      float64         `json:"usedPercent"`
	WindowEnd        json.RawMessage `json:"windowEnd"`
	SecondsRemaining *float64        `json:"secondsRemaining"`
}

// fetchDroidQuotas queries Factory Droid's subscription billing limits strictly
// read-only by reusing the user's existing local Droid CLI v2 session token.
// It NEVER performs OAuth login, NEVER calls WorkOS refresh endpoints, NEVER reads
// refresh_token, NEVER writes to ~/.factory or the OS credential store, and NEVER
// logs or returns secrets.
func (d *Driver) fetchDroidQuotas(ctx context.Context) (adapter.QuotaFetchResult, error) {
	if err := ctx.Err(); err != nil {
		return adapter.QuotaFetchResult{}, classifyDroidContextError(ctx, err)
	}

	hooks := d.getDroidTestHooks()
	now := time.Now().UTC()
	if hooks.now != nil {
		now = hooks.now().UTC()
	}

	qCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		qCtx, cancel = context.WithTimeout(ctx, d.QuotaTimeout())
		defer cancel()
	}

	binPath, binErr := adapter.ResolveHarnessBinary(
		d.binaryOverride,
		d.profile.baseName,
		fallbackDirsFor(d.profile.kind),
	)
	ctxHash := d.quotaContextFingerprintForBin(binPath)

	factoryDir := d.resolveDroidFactoryDir(hooks)
	stored, authErr := d.loadDroidStoredAuth(qCtx, factoryDir, hooks)
	if authErr != nil {
		if errors.Is(authErr, errDroidAuthNotFound) {
			if binErr != nil {
				return adapter.QuotaFetchResult{}, &adapter.QuotaError{
					Code: adapter.QuotaFailMissingExecutable,
					Err:  binErr,
				}
			}
			return adapter.QuotaFetchResult{}, &adapter.QuotaError{
				Code: adapter.QuotaFailAuthRequired,
				Err:  errors.New("Droid CLI is not signed in; run droid to sign in"),
			}
		}
		return adapter.QuotaFetchResult{}, authErr
	}

	token := strings.TrimSpace(stored.AccessToken)
	if token == "" {
		token = strings.TrimSpace(stored.AccessTokenCamel)
	}
	if token == "" {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailAuthRequired,
			Err:  errors.New("Droid CLI is not signed in; run droid to sign in"),
		}
	}

	claims := parseDroidJWTClaims(token)
	if claims.Exp > 0 && now.Unix() >= claims.Exp-droidJWTExpiryLeeway {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailAuthRequired,
			Err:  errors.New("Droid CLI login session expired; run droid to renew"),
		}
	}

	orgID := strings.TrimSpace(stored.ActiveOrganizationID)
	if orgID == "" {
		orgID = claims.OrgID
	}

	baseURL := resolveDroidAPIBaseURL(hooks.baseURL, os.Getenv("FACTORY_API_URL"), stored.Whoami)
	endpoint := baseURL + droidBillingPath

	req, err := http.NewRequestWithContext(qCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  errors.New("failed to construct Droid billing limits request"),
		}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if orgID != "" {
		req.Header.Set("X-Factory-Org-Id", orgID)
	}

	client := hooks.httpClient
	if client == nil {
		client = &http.Client{Timeout: droidQuotaTimeout}
	}

	resp, err := client.Do(req)
	if err != nil {
		return adapter.QuotaFetchResult{}, classifyDroidHTTPError(qCtx, err, token)
	}
	defer func() { _ = resp.Body.Close() }()

	rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, quotaMaxOutputBytes+1))
	if readErr != nil {
		return adapter.QuotaFetchResult{}, classifyDroidHTTPError(qCtx, readErr, token)
	}

	switch resp.StatusCode {
	case http.StatusOK:
		// proceed to parse
	case http.StatusUnauthorized, http.StatusForbidden:
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailAuthRequired,
			Err:  fmt.Errorf("Droid CLI session unauthorized (HTTP %d); run droid to sign in", resp.StatusCode),
		}
	case http.StatusTooManyRequests:
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailTransient,
			Err:  errors.New("Droid billing limits rate limited (HTTP 429); try again later"),
		}
	default:
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  fmt.Errorf("Droid billing limits request failed (HTTP %d)", resp.StatusCode),
		}
	}

	if len(rawBody) > quotaMaxOutputBytes {
		return adapter.QuotaFetchResult{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  fmt.Errorf("Droid billing limits response exceeded %d bytes", quotaMaxOutputBytes),
		}
	}

	entry, err := parseDroidBillingLimits(rawBody, claims.MaskedEmail, stored.Whoami, now)
	if err != nil {
		return adapter.QuotaFetchResult{}, err
	}

	return adapter.QuotaFetchResult{
		Entries:     []protocol.UsageQuotaEntry{entry},
		ContextHash: ctxHash,
		FetchedAt:   now,
	}, nil
}

func (d *Driver) resolveDroidFactoryDir(hooks droidQuotaTestHooks) string {
	if trimmed := strings.TrimSpace(hooks.factoryDir); trimmed != "" {
		return filepath.Clean(trimmed)
	}
	if envDir := strings.TrimSpace(os.Getenv("FACTORY_HOME")); envDir != "" {
		return filepath.Clean(envDir)
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	return filepath.Join(home, ".factory")
}

// droidQuotaFingerprint augments a non-secret base fingerprint with ONLY os.Stat
// metadata (existence, size, mtime unix nano) of Droid's v2 auth files without ever
// reading any secret or ciphertext bytes.
func (d *Driver) droidQuotaFingerprint(baseHash string) string {
	hooks := d.getDroidTestHooks()
	factoryDir := d.resolveDroidFactoryDir(hooks)

	h := sha256.New()
	_, _ = fmt.Fprintf(h, "base:%s\n", baseHash)
	_, _ = fmt.Fprintf(h, "factory_dir:%s\n", factoryDir)

	for _, name := range []string{"auth.v2.keyring", "auth.v2.file"} {
		if factoryDir == "" {
			_, _ = fmt.Fprintf(h, "auth_stat:%s=nodir\n", name)
			continue
		}
		p := filepath.Join(factoryDir, name)
		info, err := os.Stat(p)
		if err != nil {
			_, _ = fmt.Fprintf(h, "auth_stat:%s=missing\n", name)
			continue
		}
		if info.IsDir() {
			_, _ = fmt.Fprintf(h, "auth_stat:%s=dir;mtime=%d\n", name, info.ModTime().UTC().UnixNano())
			continue
		}
		_, _ = fmt.Fprintf(h, "auth_stat:%s=file;size=%d;mtime=%d\n", name, info.Size(), info.ModTime().UTC().UnixNano())
	}

	return hex.EncodeToString(h.Sum(nil))
}

func (d *Driver) loadDroidStoredAuth(
	ctx context.Context,
	factoryDir string,
	hooks droidQuotaTestHooks,
) (droidStoredAuth, error) {
	if factoryDir == "" {
		return droidStoredAuth{}, errDroidAuthNotFound
	}

	keyringAuthPath := filepath.Join(factoryDir, "auth.v2.keyring")
	fileAuthPath := filepath.Join(factoryDir, "auth.v2.file")
	fileKeyPath := filepath.Join(factoryDir, "auth.v2.key")

	hasKeyringAuth := isRegularFile(keyringAuthPath)
	hasFileAuth := isRegularFile(fileAuthPath)
	if !hasKeyringAuth && !hasFileAuth {
		return droidStoredAuth{}, errDroidAuthNotFound
	}

	disableKeyring := isTruthyEnv(os.Getenv("FACTORY_DISABLE_KEYRING"))

	type authAttempt struct {
		mode string
		run  func() (droidStoredAuth, error)
	}
	var attempts []authAttempt
	if disableKeyring {
		if hasFileAuth {
			attempts = append(attempts, authAttempt{
				mode: "file",
				run:  func() (droidStoredAuth, error) { return loadDroidFileAuth(fileAuthPath, fileKeyPath) },
			})
		}
		if hasKeyringAuth {
			attempts = append(attempts, authAttempt{
				mode: "keyring",
				run:  func() (droidStoredAuth, error) { return loadDroidKeyringAuth(ctx, keyringAuthPath, hooks.keyReader) },
			})
		}
	} else {
		if hasKeyringAuth {
			attempts = append(attempts, authAttempt{
				mode: "keyring",
				run:  func() (droidStoredAuth, error) { return loadDroidKeyringAuth(ctx, keyringAuthPath, hooks.keyReader) },
			})
		}
		if hasFileAuth {
			attempts = append(attempts, authAttempt{
				mode: "file",
				run:  func() (droidStoredAuth, error) { return loadDroidFileAuth(fileAuthPath, fileKeyPath) },
			})
		}
	}

	var firstErr error
	for _, attempt := range attempts {
		stored, err := attempt.run()
		if err == nil {
			return stored, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}

	return droidStoredAuth{}, classifyDroidAuthLoadError(ctx, firstErr)
}

func loadDroidKeyringAuth(
	ctx context.Context,
	authPath string,
	keyReader func(ctx context.Context) ([]byte, error),
) (droidStoredAuth, error) {
	if keyReader == nil {
		keyReader = readDroidKeyringKey
	}

	key, err := keyReader(ctx)
	if err != nil {
		return droidStoredAuth{}, err
	}
	defer clear(key)

	rawEnvelope, err := readFileCapped(authPath, maxDroidAuthFileBytes)
	if err != nil {
		return droidStoredAuth{}, fmt.Errorf("read Droid keyring auth file: %w", err)
	}
	defer clear(rawEnvelope)

	return decryptAndUnmarshalDroidAuth(rawEnvelope, key)
}

func loadDroidFileAuth(authPath, keyPath string) (droidStoredAuth, error) {
	rawKey, err := readFileCapped(keyPath, maxDroidKeyBlobBytes)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return droidStoredAuth{}, errDroidKeyringNotFound
		}
		return droidStoredAuth{}, fmt.Errorf("read Droid auth key file: %w", err)
	}
	defer clear(rawKey)

	key, err := decodeDroidEncryptionKey(rawKey)
	if err != nil {
		return droidStoredAuth{}, err
	}
	defer clear(key)

	rawEnvelope, err := readFileCapped(authPath, maxDroidAuthFileBytes)
	if err != nil {
		return droidStoredAuth{}, fmt.Errorf("read Droid auth file: %w", err)
	}
	defer clear(rawEnvelope)

	return decryptAndUnmarshalDroidAuth(rawEnvelope, key)
}

func decryptAndUnmarshalDroidAuth(rawEnvelope, key []byte) (droidStoredAuth, error) {
	plain, err := decryptDroidAuthEnvelope(rawEnvelope, key)
	if err != nil {
		return droidStoredAuth{}, err
	}
	defer clear(plain)

	var stored droidStoredAuth
	if err := json.Unmarshal(plain, &stored); err != nil {
		return droidStoredAuth{}, errors.New("failed to decode Droid auth payload")
	}
	return stored, nil
}

// decryptDroidAuthEnvelope decrypts Factory CLI v2's AES-256-GCM envelope formatted as
// "<base64(iv)>:<base64(tag)>:<base64(ciphertext)>" (verified live: iv=16B, tag=16B, key=32B).
// The caller MUST zero-fill the returned plaintext slice immediately after use.
func decryptDroidAuthEnvelope(rawEnvelope []byte, key []byte) ([]byte, error) {
	if len(key) != 32 {
		return nil, errors.New("invalid Droid AES-256 key length")
	}
	trimmed := bytes.TrimSpace(rawEnvelope)
	if len(trimmed) == 0 {
		return nil, errors.New("empty Droid auth envelope")
	}
	parts := bytes.Split(trimmed, []byte(":"))
	if len(parts) != 3 {
		return nil, errors.New("invalid Droid auth envelope format")
	}

	iv, err := decodeBase64Bytes(parts[0])
	if err != nil || len(iv) == 0 {
		if iv != nil {
			clear(iv)
		}
		return nil, errors.New("invalid Droid auth envelope IV")
	}
	defer clear(iv)

	tag, err := decodeBase64Bytes(parts[1])
	if err != nil || len(tag) != 16 {
		if tag != nil {
			clear(tag)
		}
		return nil, errors.New("invalid Droid auth envelope authentication tag")
	}
	defer clear(tag)

	ct, err := decodeBase64Bytes(parts[2])
	if err != nil {
		if ct != nil {
			clear(ct)
		}
		return nil, errors.New("invalid Droid auth envelope ciphertext")
	}
	defer clear(ct)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("failed to initialize Droid AES cipher")
	}
	gcm, err := cipher.NewGCMWithNonceSize(block, len(iv))
	if err != nil {
		return nil, errors.New("failed to initialize Droid AES-GCM")
	}

	sealed := make([]byte, len(ct)+len(tag))
	copy(sealed, ct)
	copy(sealed[len(ct):], tag)
	defer clear(sealed)

	plain, err := gcm.Open(nil, iv, sealed, nil)
	if err != nil {
		return nil, errors.New("failed to decrypt Droid auth envelope")
	}
	return plain, nil
}

// decodeDroidEncryptionKey normalizes a Factory CLI 32-byte AES-256 key from any of
// its verified storage encodings: raw 32 bytes, ASCII base64 (44 chars), 64-char hex,
// UTF-16LE encoded ASCII base64/hex (Windows), or hex-encoded ASCII base64 (macOS Keychain).
// Never includes key material in returned errors.
func decodeDroidEncryptionKey(raw []byte) ([]byte, error) {
	if len(raw) == 0 {
		return nil, errors.New("empty Droid encryption key")
	}
	if len(raw) == 32 {
		key := make([]byte, 32)
		copy(key, raw)
		return key, nil
	}

	candidate := raw
	var utf16Buf []byte
	if collapsed, ok := tryCollapseUTF16LEASCII(raw); ok {
		utf16Buf = collapsed
		defer clear(utf16Buf)
		candidate = utf16Buf
	}

	trimmed := bytes.TrimSpace(bytes.TrimRight(candidate, "\x00"))
	if len(trimmed) == 0 {
		return nil, errors.New("empty Droid encryption key")
	}

	if key, ok := tryDecodeBase64Key32(trimmed); ok {
		return key, nil
	}

	if len(trimmed) >= 64 && len(trimmed)%2 == 0 && isASCIIHexBytes(trimmed) {
		hexDecoded := make([]byte, hex.DecodedLen(len(trimmed)))
		n, err := hex.Decode(hexDecoded, trimmed)
		if err == nil {
			hexDecoded = hexDecoded[:n]
			if len(hexDecoded) == 32 {
				return hexDecoded, nil
			}
			defer clear(hexDecoded)

			inner := bytes.TrimSpace(bytes.TrimRight(hexDecoded, "\x00"))
			if key, ok := tryDecodeBase64Key32(inner); ok {
				return key, nil
			}
			if collapsed, ok := tryCollapseUTF16LEASCII(hexDecoded); ok {
				defer clear(collapsed)
				if key, ok := tryDecodeBase64Key32(bytes.TrimSpace(bytes.TrimRight(collapsed, "\x00"))); ok {
					return key, nil
				}
			}
		} else {
			clear(hexDecoded)
		}
	}

	return nil, errors.New("invalid Droid encryption key format")
}

func tryDecodeBase64Key32(b []byte) ([]byte, bool) {
	decoded, err := decodeBase64Bytes(b)
	if err != nil {
		if decoded != nil {
			clear(decoded)
		}
		return nil, false
	}
	if len(decoded) != 32 {
		clear(decoded)
		return nil, false
	}
	return decoded, true
}

func decodeBase64Bytes(b []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(b)
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		out := make([]byte, enc.DecodedLen(len(trimmed)))
		n, err := enc.Decode(out, trimmed)
		if err == nil {
			return out[:n], nil
		}
		clear(out)
	}
	return nil, errors.New("invalid base64 data")
}

func tryCollapseUTF16LEASCII(raw []byte) ([]byte, bool) {
	if len(raw) < 64 || len(raw)%2 != 0 {
		return nil, false
	}
	out := make([]byte, 0, len(raw)/2)
	sawNonZero := false
	for i := 0; i < len(raw); i += 2 {
		lo, hi := raw[i], raw[i+1]
		if hi != 0 {
			clear(out)
			return nil, false
		}
		if lo == 0 {
			// Allow trailing NUL code units only.
			for j := i; j < len(raw); j++ {
				if raw[j] != 0 {
					clear(out)
					return nil, false
				}
			}
			break
		}
		if lo >= 0x80 {
			clear(out)
			return nil, false
		}
		sawNonZero = true
		out = append(out, lo)
	}
	if !sawNonZero {
		clear(out)
		return nil, false
	}
	return out, true
}

func isASCIIHexBytes(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// parseDroidJWTClaims inspects the unverified JWT payload locally to extract
// masked account label, org_id, and exp timestamp. Raw email is masked immediately
// and never retained.
func parseDroidJWTClaims(token string) droidJWTClaims {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
		return droidJWTClaims{}
	}

	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		payload, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return droidJWTClaims{}
		}
	}
	defer clear(payload)

	var raw struct {
		Email string          `json:"email"`
		OrgID string          `json:"org_id"`
		Exp   json.RawMessage `json:"exp"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return droidJWTClaims{}
	}

	return droidJWTClaims{
		MaskedEmail: protocol.MaskAccountLabel(raw.Email),
		OrgID:       strings.TrimSpace(raw.OrgID),
		Exp:         parseJSONUnixSeconds(raw.Exp),
	}
}

func parseJSONUnixSeconds(raw json.RawMessage) int64 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	if iv, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return iv
	}
	if fv, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(fv) && !math.IsInf(fv, 0) {
		return int64(fv)
	}
	return 0
}

func resolveDroidAPIBaseURL(testBaseURL, envBaseURL string, whoami *droidWhoami) string {
	if trimmed := strings.TrimSpace(testBaseURL); trimmed != "" {
		return strings.TrimRight(trimmed, "/")
	}
	if validated := validateHTTPSBaseURL(envBaseURL, false); validated != "" {
		return validated
	}
	// Note: whoami.PremBaseHostV2 (e.g. https://prem.factory.ai) is Factory's LLM
	// inference edge host, NOT the billing API host — routing /api/billing/limits
	// there returns HTTP 404. Billing limits live on api.factory.ai (or api.eu.factory.ai).
	if whoami != nil && strings.EqualFold(strings.TrimSpace(whoami.InferenceRegion), "eu") {
		return droidEUAPIBase
	}
	return droidDefaultAPIBase
}

func validateHTTPSBaseURL(raw string, allowBareHost bool) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n") {
		return ""
	}
	candidate := trimmed
	if !strings.Contains(candidate, "://") {
		if !allowBareHost {
			return ""
		}
		candidate = "https://" + candidate
	}
	u, err := url.Parse(candidate)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
		return ""
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	path := strings.TrimRight(u.Path, "/")
	return "https://" + u.Host + path
}

func parseDroidBillingLimits(
	raw []byte,
	maskedAccount string,
	whoami *droidWhoami,
	now time.Time,
) (protocol.UsageQuotaEntry, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return protocol.UsageQuotaEntry{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  errors.New("Droid billing limits returned empty response"),
		}
	}

	var payload droidBillingLimitsResponse
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return protocol.UsageQuotaEntry{}, &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  errors.New("failed to decode Droid billing limits JSON"),
		}
	}

	fetchedAt := now.UTC()
	windows := make([]protocol.UsageQuotaWindow, 0, 6)
	if payload.Limits != nil {
		windows = appendDroidLimitGroup(windows, "standard", "Standard", payload.Limits.Standard, fetchedAt)
		windows = appendDroidLimitGroup(windows, "core", "Droid Core", payload.Limits.Core, fetchedAt)
	}

	plan := ""
	if whoami != nil && whoami.IsEnterprise {
		plan = "Enterprise"
	}

	creditsBalance := ""
	if payload.ExtraUsageBalanceCents != nil &&
		!math.IsNaN(*payload.ExtraUsageBalanceCents) &&
		!math.IsInf(*payload.ExtraUsageBalanceCents, 0) &&
		*payload.ExtraUsageBalanceCents > 0 {
		creditsBalance = fmt.Sprintf("$%.2f", *payload.ExtraUsageBalanceCents/100)
	}

	return protocol.UsageQuotaEntry{
		ID:             "droid",
		Harness:        protocol.HarnessDroid,
		DisplayName:    "Droid",
		Brand:          protocol.BrandDroid,
		AccountLabel:   protocol.MaskAccountLabel(maskedAccount),
		Plan:           plan,
		Status:         protocol.QuotaStatusReady,
		Source:         protocol.QuotaSourceDroidLimits,
		Windows:        windows,
		CreditsBalance: creditsBalance,
		FetchedAt:      &fetchedAt,
	}, nil
}

func appendDroidLimitGroup(
	dst []protocol.UsageQuotaWindow,
	idPrefix string,
	groupLabel string,
	grp *droidLimitGroup,
	now time.Time,
) []protocol.UsageQuotaWindow {
	if grp == nil {
		return dst
	}
	specs := []struct {
		suffix      string
		label       string
		kind        string
		durationMin int64
		win         *droidLimitWindow
	}{
		{suffix: "5h", label: "5h", kind: protocol.QuotaWindowKind5H, durationMin: 300, win: grp.FiveHour},
		{suffix: "weekly", label: "Weekly", kind: protocol.QuotaWindowKindWeekly, durationMin: 10080, win: grp.Weekly},
		{suffix: "monthly", label: "Monthly", kind: protocol.QuotaWindowKindMonthly, durationMin: 43200, win: grp.Monthly},
	}

	for _, sp := range specs {
		if sp.win == nil {
			continue
		}
		used := protocol.ClampPercent(sp.win.UsedPercent)
		rem := protocol.ClampPercent(100 - used)
		resetsAt := parseDroidWindowReset(sp.win.WindowEnd, sp.win.SecondsRemaining, now)

		dst = append(dst, protocol.UsageQuotaWindow{
			ID:               idPrefix + "-" + sp.suffix,
			Group:            groupLabel,
			Label:            sp.label,
			WindowKind:       sp.kind,
			DurationMinutes:  sp.durationMin,
			UsedPercent:      used,
			RemainingPercent: rem,
			HasPercent:       true,
			ResetsAt:         resetsAt,
			Status:           protocol.ComputeQuotaWindowStatus(used, true, nil),
		})
	}
	return dst
}

func parseDroidWindowReset(rawWindowEnd json.RawMessage, secondsRemaining *float64, now time.Time) *time.Time {
	if t := parseDroidWindowEnd(rawWindowEnd); t != nil {
		return t
	}
	if secondsRemaining != nil && !math.IsNaN(*secondsRemaining) && !math.IsInf(*secondsRemaining, 0) && *secondsRemaining > 0 {
		whole, frac := math.Modf(*secondsRemaining)
		dur := time.Duration(int64(whole))*time.Second + time.Duration(math.Round(frac*float64(time.Second)))
		if dur > 0 {
			t := now.Add(dur).UTC()
			return &t
		}
	}
	return nil
}

func parseDroidWindowEnd(raw json.RawMessage) *time.Time {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil
		}
		if parsed, err := time.Parse(time.RFC3339Nano, s); err == nil {
			utc := parsed.UTC()
			return &utc
		}
		if parsed, err := time.Parse(time.RFC3339, s); err == nil {
			utc := parsed.UTC()
			return &utc
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 && !math.IsNaN(f) && !math.IsInf(f, 0) {
			utc := time.UnixMilli(int64(math.Round(f))).UTC()
			return &utc
		}
		return nil
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && f > 0 && !math.IsNaN(f) && !math.IsInf(f, 0) {
		utc := time.UnixMilli(int64(math.Round(f))).UTC()
		return &utc
	}
	return nil
}

func classifyDroidContextError(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTimeout, Err: err}
	}
	return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: err}
}

func classifyDroidAuthLoadError(ctx context.Context, err error) error {
	if err == nil {
		return &adapter.QuotaError{
			Code: adapter.QuotaFailAuthRequired,
			Err:  errors.New("Droid CLI is not signed in; run droid to sign in"),
		}
	}
	var existing *adapter.QuotaError
	if errors.As(err, &existing) {
		return existing
	}
	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTimeout, Err: err}
	}
	if errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: err}
	}
	if errors.Is(err, errDroidKeyringNotFound) {
		return &adapter.QuotaError{
			Code: adapter.QuotaFailAuthRequired,
			Err:  errors.New("Droid CLI credentials not found in OS keyring; run droid to sign in"),
		}
	}
	if errors.Is(err, errDroidKeyringUnavailable) {
		return &adapter.QuotaError{
			Code: adapter.QuotaFailFailed,
			Err:  err,
		}
	}
	return &adapter.QuotaError{
		Code: adapter.QuotaFailAuthRequired,
		Err:  err,
	}
}

func classifyDroidHTTPError(ctx context.Context, err error, secretToken string) error {
	cleanMsg := sanitizeDroidSecret(err.Error(), secretToken)
	safeErr := errors.New(cleanMsg)

	if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTimeout, Err: safeErr}
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return &adapter.QuotaError{Code: adapter.QuotaFailTimeout, Err: safeErr}
	}
	if errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
		return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: safeErr}
	}
	return &adapter.QuotaError{Code: adapter.QuotaFailTransient, Err: safeErr}
}

func sanitizeDroidSecret(text, secret string) string {
	if secret == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "[redacted]")
}

func readFileCapped(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		clear(data)
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		clear(data)
		return nil, fmt.Errorf("file exceeded maximum size of %d bytes", maxBytes)
	}
	return data, nil
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isTruthyEnv(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}
