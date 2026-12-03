// Package pairmodel defines the zero-dependency PairedClient record and Store
// contract shared between internal/store and internal/transport without coupling
// SQLite into mobile client builds or WebSocket/SSH into the persistence layer.
package pairmodel

import (
	"context"
	"time"
)

// PairedClient represents metadata for a paired desktop or mobile device.
// Plaintext bearer tokens are never stored; only SHA-256 digests are persisted.
type PairedClient struct {
	ID             string    `json:"id"`
	ClientName     string    `json:"client_name"`
	ClientPlatform string    `json:"client_platform"`
	IssuedAt       time.Time `json:"issued_at"`
	LastSeenAt     time.Time `json:"last_seen_at"`
	Revoked        bool      `json:"revoked"`
}

// Store abstracts persistence and constant-time verification of paired tokens.
type Store interface {
	RecordPairedToken(ctx context.Context, id, clientName, platform, tokenSHA256Hex string) error
	VerifyPairedToken(ctx context.Context, rawToken string) (bool, error)
	ListPairedClients(ctx context.Context) ([]PairedClient, error)
	RevokePairedClient(ctx context.Context, id string) error
}
