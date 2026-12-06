// Package peercli implements the lightweight loopback JSON-RPC client and CLI
// subcommands backing `skeind peer <subcommand>`.
//
// Hard Invariants:
//   - Zero dependency on github.com/egoist/mygo or any GUI toolkit.
//   - Zero daemon/store startup overhead; communicates strictly over loopback
//     WebSocket JSON-RPC 2.0 using existing skeind auth.handshake semantics.
package peercli

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

// Environment variables used for peer CLI credential discovery.
const (
	EnvCredFile  = "SKEIN_PEER_CRED_FILE"
	EnvAddr      = "SKEIN_PEER_ADDR"
	EnvToken     = "SKEIN_PEER_TOKEN"
	EnvSessionID = "SKEIN_SESSION_ID"
	EnvProjectID = "SKEIN_PROJECT_ID"
)

// Credentials holds the loopback endpoint, bearer token, and session/project
// context injected by skeind for a managed agent subprocess.
type Credentials struct {
	Addr      string `json:"addr,omitempty"`
	WSURL     string `json:"ws_url,omitempty"`
	Token     string `json:"token"`
	SessionID string `json:"session_id,omitempty"`
	ProjectID string `json:"project_id,omitempty"`
}

// DiscoverCredentials resolves peer credentials with strict priority:
//  1. JSON file pointed to by SKEIN_PEER_CRED_FILE.
//  2. Environment variables SKEIN_PEER_ADDR + SKEIN_PEER_TOKEN
//     (and optional SKEIN_SESSION_ID / SKEIN_PROJECT_ID).
func DiscoverCredentials(lookupEnv func(string) (string, bool)) (Credentials, error) {
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	getEnv := func(key string) string {
		if v, ok := lookupEnv(key); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}

	var creds Credentials
	if credFile := getEnv(EnvCredFile); credFile != "" {
		raw, err := os.ReadFile(credFile)
		if err != nil {
			return Credentials{}, protocol.NewRPCError(
				protocol.CodeUnauthorized,
				protocol.ErrUnauthorized,
				fmt.Sprintf("failed to read %s (%s): %v", EnvCredFile, credFile, err),
				map[string]any{"env": EnvCredFile, "path": credFile},
			)
		}
		if err := json.Unmarshal(raw, &creds); err != nil {
			return Credentials{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("failed to parse %s (%s): %v", EnvCredFile, credFile, err),
				map[string]any{"env": EnvCredFile, "path": credFile},
			)
		}
		creds.Addr = strings.TrimSpace(creds.Addr)
		creds.WSURL = strings.TrimSpace(creds.WSURL)
		creds.Token = strings.TrimSpace(creds.Token)
		creds.SessionID = strings.TrimSpace(creds.SessionID)
		creds.ProjectID = strings.TrimSpace(creds.ProjectID)

		if creds.SessionID == "" {
			creds.SessionID = getEnv(EnvSessionID)
		}
		if creds.ProjectID == "" {
			creds.ProjectID = getEnv(EnvProjectID)
		}
		if creds.WSURL == "" && creds.Addr == "" {
			creds.Addr = getEnv(EnvAddr)
		}
		if creds.Token == "" {
			creds.Token = getEnv(EnvToken)
		}
	} else {
		creds = Credentials{
			Addr:      getEnv(EnvAddr),
			Token:     getEnv(EnvToken),
			SessionID: getEnv(EnvSessionID),
			ProjectID: getEnv(EnvProjectID),
		}
	}

	rawEndpoint := creds.WSURL
	if rawEndpoint == "" {
		rawEndpoint = creds.Addr
	}
	if rawEndpoint == "" {
		return Credentials{}, protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			fmt.Sprintf("missing peer endpoint: set %s or %s", EnvCredFile, EnvAddr),
			map[string]any{"env": EnvAddr},
		)
	}
	wsURL, err := DeriveWSURL(rawEndpoint)
	if err != nil {
		return Credentials{}, err
	}
	creds.WSURL = wsURL

	if creds.Token == "" {
		return Credentials{}, protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			fmt.Sprintf("missing peer bearer token: set %s or %s", EnvCredFile, EnvToken),
			map[string]any{"env": EnvToken},
		)
	}

	return creds, nil
}

// DeriveWSURL normalizes a loopback HTTP, WS, or host:port address into a
// canonical `ws://<loopback>/ws` URL, rejecting non-loopback hosts.
func DeriveWSURL(rawAddr string) (string, error) {
	trimmed := strings.TrimSpace(rawAddr)
	if trimmed == "" {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"peer endpoint address is empty",
			nil,
		)
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "ws://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid peer endpoint URL %q: %v", rawAddr, err),
			map[string]any{"addr": rawAddr},
		)
	}

	switch strings.ToLower(u.Scheme) {
	case "ws":
	case "http":
		u.Scheme = "ws"
	default:
		return "", protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("peer CLI requires loopback http:// or ws:// endpoint, got %q", u.Scheme),
			map[string]any{"scheme": u.Scheme},
		)
	}

	host := u.Hostname()
	if !isLoopbackHost(host) {
		return "", protocol.NewRPCError(
			protocol.CodePolicyViolation,
			protocol.ErrInvalidParams,
			fmt.Sprintf("peer CLI refuses non-loopback host %q", host),
			map[string]any{"host": host},
		)
	}

	if u.Path == "" || u.Path == "/" {
		u.Path = "/ws"
	}
	return u.String(), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
