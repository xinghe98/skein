package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultPeerMessageLimit = 200

// PeerMessageFilter selects persisted peer messages from the SQLite mailbox.
type PeerMessageFilter struct {
	ProjectID   string
	SessionID   string // matches direct messages (to_session_id = SessionID) and, unless DirectOnly, project broadcasts from other peers; IncludeSent also matches messages sent by SessionID
	DirectOnly  bool
	UnreadOnly  bool
	IncludeSent bool
	ReplyToID   string
	Limit       int
}

// InsertPeerMessage persists a new peer-to-peer or project-broadcast message via writeDB.
func (s *Store) InsertPeerMessage(ctx context.Context, msg protocol.PeerMessage) (protocol.PeerMessage, error) {
	msg.ProjectID = strings.TrimSpace(msg.ProjectID)
	msg.FromSessionID = strings.TrimSpace(msg.FromSessionID)
	msg.ToSessionID = strings.TrimSpace(msg.ToSessionID)
	msg.ReplyToID = strings.TrimSpace(msg.ReplyToID)
	if msg.ProjectID == "" || msg.FromSessionID == "" || strings.TrimSpace(msg.Body) == "" {
		return protocol.PeerMessage{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"peer message project_id, from_session_id, and body are required",
			nil,
		)
	}

	if msg.Kind == "" {
		msg.Kind = protocol.PeerMsgInfo
	} else if !msg.Kind.Valid() {
		return protocol.PeerMessage{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid peer message kind %q", msg.Kind),
			map[string]any{"kind": string(msg.Kind)},
		)
	}

	msg.ID = strings.TrimSpace(msg.ID)
	if msg.ID == "" {
		id, err := randomHexID("pmsg_")
		if err != nil {
			return protocol.PeerMessage{}, err
		}
		msg.ID = id
	}

	artifacts := msg.Artifacts
	if artifacts == nil {
		artifacts = []string{}
	}
	artifactsBytes, err := json.Marshal(artifacts)
	if err != nil {
		return protocol.PeerMessage{}, fmt.Errorf("store: marshal peer message artifacts: %w", err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	createdAt := now
	if !msg.CreatedAt.IsZero() {
		createdAt = msg.CreatedAt.UTC().Truncate(time.Millisecond)
	}
	createdMs := createdAt.UnixMilli()

	var readAtMs int64
	if msg.ReadAt != nil && !msg.ReadAt.IsZero() {
		t := msg.ReadAt.UTC().Truncate(time.Millisecond)
		msg.ReadAt = &t
		readAtMs = t.UnixMilli()
	} else {
		msg.ReadAt = nil
	}

	_, err = s.writeDB.ExecContext(ctx, `
		INSERT INTO peer_messages (
			id, project_id, from_session_id, to_session_id, kind, reply_to_id,
			body, artifacts_json, hop_depth, delivered_seq, read_at_ms, created_at_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, msg.ID, msg.ProjectID, msg.FromSessionID, msg.ToSessionID, string(msg.Kind), msg.ReplyToID,
		msg.Body, string(artifactsBytes), msg.HopDepth, msg.DeliveredSeq, readAtMs, createdMs)
	if err != nil {
		return protocol.PeerMessage{}, fmt.Errorf("store: insert peer message %q: %w", msg.ID, err)
	}

	msg.CreatedAt = createdAt
	if len(artifacts) == 0 {
		msg.Artifacts = nil
	} else {
		msg.Artifacts = append([]string(nil), artifacts...)
	}
	return msg, nil
}

// UpdatePeerMessageDeliveredSeq records the persisted EventPeerMessage sequence on a peer message row
// when not yet set, so hydrated ListPeerMessages results retain exact timeline ordering parity.
func (s *Store) UpdatePeerMessageDeliveredSeq(ctx context.Context, messageID string, deliveredSeq uint64) error {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" || deliveredSeq == 0 {
		return nil
	}
	if _, err := s.writeDB.ExecContext(ctx, `
		UPDATE peer_messages
		SET delivered_seq = ?
		WHERE id = ? AND delivered_seq = 0
	`, deliveredSeq, messageID); err != nil {
		return fmt.Errorf("store: update peer message delivered_seq %q: %w", messageID, err)
	}
	return nil
}

// GetPeerMessage fetches a single persisted peer message by ID via readDB.
func (s *Store) GetPeerMessage(ctx context.Context, messageID string) (protocol.PeerMessage, bool, error) {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return protocol.PeerMessage{}, false, nil
	}

	row := s.readDB.QueryRowContext(ctx, `
		SELECT m.id, m.project_id, m.from_session_id,
		       COALESCE(sf.title, ''), COALESCE(sf.harness, ''),
		       m.to_session_id, COALESCE(st.title, ''), COALESCE(st.harness, ''),
		       m.kind, m.reply_to_id, m.body, m.artifacts_json,
		       m.hop_depth, m.delivered_seq, m.read_at_ms, m.created_at_ms
		FROM peer_messages m
		LEFT JOIN sessions sf ON sf.id = m.from_session_id
		LEFT JOIN sessions st ON st.id = m.to_session_id
		WHERE m.id = ?
	`, messageID)

	msg, err := scanPeerMessage(row)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.PeerMessage{}, false, nil
	}
	if err != nil {
		return protocol.PeerMessage{}, false, fmt.Errorf("store: get peer message %q: %w", messageID, err)
	}
	return msg, true, nil
}

// ListPeerMessages lists persisted peer messages ordered newest-first via readDB.
func (s *Store) ListPeerMessages(ctx context.Context, filter PeerMessageFilter) ([]protocol.PeerMessage, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = defaultPeerMessageLimit
	}

	var (
		query strings.Builder
		args  []any
	)
	query.WriteString(`
		SELECT m.id, m.project_id, m.from_session_id,
		       COALESCE(sf.title, ''), COALESCE(sf.harness, ''),
		       m.to_session_id, COALESCE(st.title, ''), COALESCE(st.harness, ''),
		       m.kind, m.reply_to_id, m.body, m.artifacts_json,
		       m.hop_depth, m.delivered_seq, m.read_at_ms, m.created_at_ms
		FROM peer_messages m
		LEFT JOIN sessions sf ON sf.id = m.from_session_id
		LEFT JOIN sessions st ON st.id = m.to_session_id
		WHERE 1 = 1
	`)

	if projectID := strings.TrimSpace(filter.ProjectID); projectID != "" {
		query.WriteString(" AND m.project_id = ?")
		args = append(args, projectID)
	}
	if sessionID := strings.TrimSpace(filter.SessionID); sessionID != "" {
		if filter.DirectOnly {
			query.WriteString(" AND m.to_session_id = ?")
			args = append(args, sessionID)
		} else if filter.IncludeSent {
			query.WriteString(" AND (m.to_session_id = ? OR (m.to_session_id = '' AND m.from_session_id != ?) OR m.from_session_id = ?)")
			args = append(args, sessionID, sessionID, sessionID)
		} else {
			query.WriteString(" AND (m.to_session_id = ? OR (m.to_session_id = '' AND m.from_session_id != ?))")
			args = append(args, sessionID, sessionID)
		}
	}
	if filter.UnreadOnly {
		query.WriteString(" AND m.read_at_ms = 0")
	}
	if replyTo := strings.TrimSpace(filter.ReplyToID); replyTo != "" {
		query.WriteString(" AND m.reply_to_id = ?")
		args = append(args, replyTo)
	}
	query.WriteString(" ORDER BY m.created_at_ms DESC, m.id DESC LIMIT ?")
	args = append(args, limit)

	rows, err := s.readDB.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("store: list peer messages: %w", err)
	}
	defer rows.Close()

	out := []protocol.PeerMessage{}
	for rows.Next() {
		msg, err := scanPeerMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan peer message: %w", err)
		}
		out = append(out, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate peer messages: %w", err)
	}
	return out, nil
}

// CountUnreadPeerMessages counts unread direct and peer-broadcast messages for sessionID via readDB.
func (s *Store) CountUnreadPeerMessages(ctx context.Context, projectID, sessionID string) (int, error) {
	projectID = strings.TrimSpace(projectID)
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return 0, nil
	}

	var (
		query strings.Builder
		args  []any
	)
	query.WriteString(`
		SELECT COUNT(*)
		FROM peer_messages
		WHERE read_at_ms = 0
		  AND (to_session_id = ? OR (to_session_id = '' AND from_session_id != ?))
	`)
	args = append(args, sessionID, sessionID)
	if projectID != "" {
		query.WriteString(" AND project_id = ?")
		args = append(args, projectID)
	}

	var count int
	if err := s.readDB.QueryRowContext(ctx, query.String(), args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("store: count unread peer messages for %q: %w", sessionID, err)
	}
	return count, nil
}

// MarkPeerMessagesRead marks either explicit messageIDs or all unread messages addressed
// to sessionID (including project broadcasts from other sessions) as read via writeDB.
func (s *Store) MarkPeerMessagesRead(ctx context.Context, projectID, sessionID string, messageIDs []string) (int64, error) {
	projectID = strings.TrimSpace(projectID)
	sessionID = strings.TrimSpace(sessionID)

	cleanedIDs := make([]string, 0, len(messageIDs))
	seen := make(map[string]struct{}, len(messageIDs))
	for _, raw := range messageIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleanedIDs = append(cleanedIDs, id)
	}

	if len(cleanedIDs) == 0 && sessionID == "" {
		return 0, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"either session_id or message_ids is required to mark peer messages read",
			nil,
		)
	}

	nowMs := time.Now().UTC().UnixMilli()
	var (
		query strings.Builder
		args  []any
	)
	query.WriteString("UPDATE peer_messages SET read_at_ms = ? WHERE read_at_ms = 0")
	args = append(args, nowMs)

	if projectID != "" {
		query.WriteString(" AND project_id = ?")
		args = append(args, projectID)
	}

	if len(cleanedIDs) > 0 {
		placeholders := make([]string, len(cleanedIDs))
		for i, id := range cleanedIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		query.WriteString(" AND id IN (" + strings.Join(placeholders, ",") + ")")
		if sessionID != "" {
			query.WriteString(" AND (to_session_id = ? OR to_session_id = '')")
			args = append(args, sessionID)
		}
	} else {
		query.WriteString(" AND (to_session_id = ? OR (to_session_id = '' AND from_session_id != ?))")
		args = append(args, sessionID, sessionID)
	}

	res, err := s.writeDB.ExecContext(ctx, query.String(), args...)
	if err != nil {
		return 0, fmt.Errorf("store: mark peer messages read: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// UpsertPeerClaim inserts or updates an advisory path claim keyed by (project_id, session_id, path_glob) via writeDB.
func (s *Store) UpsertPeerClaim(ctx context.Context, claim protocol.PeerClaim) (protocol.PeerClaim, error) {
	claim.ProjectID = strings.TrimSpace(claim.ProjectID)
	claim.SessionID = strings.TrimSpace(claim.SessionID)
	claim.PathGlob = normalizePeerPathGlob(claim.PathGlob)
	claim.Note = strings.TrimSpace(claim.Note)
	if claim.ProjectID == "" || claim.SessionID == "" || claim.PathGlob == "" {
		return protocol.PeerClaim{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"peer claim project_id, session_id, and path_glob are required",
			nil,
		)
	}

	claim.ID = strings.TrimSpace(claim.ID)
	if claim.ID == "" {
		id, err := randomHexID("pclm_")
		if err != nil {
			return protocol.PeerClaim{}, err
		}
		claim.ID = id
	}

	createdAt := time.Now().UTC().Truncate(time.Millisecond)
	if !claim.CreatedAt.IsZero() {
		createdAt = claim.CreatedAt.UTC().Truncate(time.Millisecond)
	}
	createdMs := createdAt.UnixMilli()

	var persistedID string
	err := s.writeDB.QueryRowContext(ctx, `
		INSERT INTO peer_claims (id, project_id, session_id, path_glob, note, created_at_ms)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, session_id, path_glob) DO UPDATE SET
			note          = excluded.note,
			created_at_ms = excluded.created_at_ms
		RETURNING id
	`, claim.ID, claim.ProjectID, claim.SessionID, claim.PathGlob, claim.Note, createdMs).Scan(&persistedID)
	if err != nil {
		return protocol.PeerClaim{}, fmt.Errorf("store: upsert peer claim (%s/%s): %w", claim.SessionID, claim.PathGlob, err)
	}

	claim.ID = persistedID
	claim.CreatedAt = createdAt
	return claim, nil
}

// ReleasePeerClaims deletes either specific path_globs or all claims held by (projectID, sessionID) via writeDB.
func (s *Store) ReleasePeerClaims(ctx context.Context, projectID, sessionID string, pathGlobs []string) (int64, error) {
	projectID = strings.TrimSpace(projectID)
	sessionID = strings.TrimSpace(sessionID)
	if projectID == "" || sessionID == "" {
		return 0, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"project_id and session_id are required to release peer claims",
			nil,
		)
	}

	normalized := make([]string, 0, len(pathGlobs))
	seen := make(map[string]struct{}, len(pathGlobs))
	for _, raw := range pathGlobs {
		p := normalizePeerPathGlob(raw)
		if p == "" {
			continue
		}
		if _, dup := seen[p]; dup {
			continue
		}
		seen[p] = struct{}{}
		normalized = append(normalized, p)
	}

	var (
		res sql.Result
		err error
	)
	if len(normalized) == 0 {
		res, err = s.writeDB.ExecContext(ctx, `
			DELETE FROM peer_claims
			WHERE project_id = ? AND session_id = ?
		`, projectID, sessionID)
	} else {
		placeholders := make([]string, len(normalized))
		args := make([]any, 0, len(normalized)+2)
		args = append(args, projectID, sessionID)
		for i, p := range normalized {
			placeholders[i] = "?"
			args = append(args, p)
		}
		res, err = s.writeDB.ExecContext(ctx, `
			DELETE FROM peer_claims
			WHERE project_id = ? AND session_id = ? AND path_glob IN (`+strings.Join(placeholders, ",")+`)
		`, args...)
	}
	if err != nil {
		return 0, fmt.Errorf("store: release peer claims for %q: %w", sessionID, err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListPeerClaims returns active path claims filtered by projectID and optional sessionID via readDB.
func (s *Store) ListPeerClaims(ctx context.Context, projectID, sessionID string) ([]protocol.PeerClaim, error) {
	projectID = strings.TrimSpace(projectID)
	sessionID = strings.TrimSpace(sessionID)

	var (
		query strings.Builder
		args  []any
	)
	query.WriteString(`
		SELECT id, project_id, session_id, path_glob, note, created_at_ms
		FROM peer_claims
		WHERE 1 = 1
	`)
	if projectID != "" {
		query.WriteString(" AND project_id = ?")
		args = append(args, projectID)
	}
	if sessionID != "" {
		query.WriteString(" AND session_id = ?")
		args = append(args, sessionID)
	}
	query.WriteString(" ORDER BY created_at_ms ASC, id ASC")

	rows, err := s.readDB.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("store: list peer claims: %w", err)
	}
	defer rows.Close()

	out := []protocol.PeerClaim{}
	for rows.Next() {
		var (
			c         protocol.PeerClaim
			createdMs int64
		)
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.SessionID, &c.PathGlob, &c.Note, &createdMs); err != nil {
			return nil, fmt.Errorf("store: scan peer claim: %w", err)
		}
		c.CreatedAt = time.UnixMilli(createdMs).UTC()
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate peer claims: %w", err)
	}
	return out, nil
}

// GetPeerPolicy fetches a persisted peer policy override for projectID ("" for host-level override) via readDB.
func (s *Store) GetPeerPolicy(ctx context.Context, projectID string) (protocol.PeerPolicy, bool, error) {
	projectID = strings.TrimSpace(projectID)
	var policyJSON string
	err := s.readDB.QueryRowContext(ctx, `
		SELECT policy_json
		FROM peer_policies
		WHERE project_id = ?
	`, projectID).Scan(&policyJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.PeerPolicy{}, false, nil
	}
	if err != nil {
		return protocol.PeerPolicy{}, false, fmt.Errorf("store: get peer policy %q: %w", projectID, err)
	}

	policy := protocol.DefaultPeerPolicy()
	if err := json.Unmarshal([]byte(policyJSON), &policy); err != nil {
		return protocol.PeerPolicy{}, false, fmt.Errorf("store: decode peer policy %q: %w", projectID, err)
	}
	return policy, true, nil
}

// UpsertPeerPolicy validates and persists a peer policy override for projectID ("" for host-level override) via writeDB.
func (s *Store) UpsertPeerPolicy(ctx context.Context, projectID string, policy protocol.PeerPolicy) error {
	projectID = strings.TrimSpace(projectID)
	if err := policy.Validate(); err != nil {
		return err
	}

	policyBytes, err := json.Marshal(policy)
	if err != nil {
		return fmt.Errorf("store: marshal peer policy %q: %w", projectID, err)
	}
	updatedMs := time.Now().UTC().UnixMilli()

	_, err = s.writeDB.ExecContext(ctx, `
		INSERT INTO peer_policies (project_id, policy_json, updated_at_ms)
		VALUES (?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET
			policy_json   = excluded.policy_json,
			updated_at_ms = excluded.updated_at_ms
	`, projectID, string(policyBytes), updatedMs)
	if err != nil {
		return fmt.Errorf("store: upsert peer policy %q: %w", projectID, err)
	}
	return nil
}

type peerMessageScanner interface {
	Scan(dest ...any) error
}

func scanPeerMessage(scanner peerMessageScanner) (protocol.PeerMessage, error) {
	var (
		msg           protocol.PeerMessage
		fromHarness   string
		toHarness     string
		kind          string
		artifactsJSON string
		readAtMs      int64
		createdAtMs   int64
	)
	if err := scanner.Scan(
		&msg.ID,
		&msg.ProjectID,
		&msg.FromSessionID,
		&msg.FromTitle,
		&fromHarness,
		&msg.ToSessionID,
		&msg.ToTitle,
		&toHarness,
		&kind,
		&msg.ReplyToID,
		&msg.Body,
		&artifactsJSON,
		&msg.HopDepth,
		&msg.DeliveredSeq,
		&readAtMs,
		&createdAtMs,
	); err != nil {
		return protocol.PeerMessage{}, err
	}
	msg.FromHarness = protocol.HarnessKind(fromHarness)
	msg.ToHarness = protocol.HarnessKind(toHarness)
	msg.Kind = protocol.PeerMessageKind(kind)
	if strings.TrimSpace(artifactsJSON) != "" {
		var artifacts []string
		if err := json.Unmarshal([]byte(artifactsJSON), &artifacts); err == nil && len(artifacts) > 0 {
			msg.Artifacts = artifacts
		}
	}
	if readAtMs > 0 {
		t := time.UnixMilli(readAtMs).UTC()
		msg.ReadAt = &t
	}
	msg.CreatedAt = time.UnixMilli(createdAtMs).UTC()
	return msg, nil
}

func normalizePeerPathGlob(raw string) string {
	return strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
}
