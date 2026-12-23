package store_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPeerBusMigrationIdempotentRerun(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "peer-bus-mig.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("initial store.Open: %v", err)
	}
	if err := st.UpsertPeerPolicy(ctx, "", protocol.DefaultPeerPolicy()); err != nil {
		_ = st.Close()
		t.Fatalf("UpsertPeerPolicy host default: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close initial store: %v", err)
	}

	versions := readAppliedSchemaVersions(t, ctx, dbPath)
	if len(versions) != 15 || versions[14] != 15 {
		t.Fatalf("schema_migrations versions = %v, want [1 2 3 4 5 6 7 8 9 10 11 12 13 14 15]", versions)
	}

	// Simulate deleting version 5 from schema_migrations so 005_peer_bus.sql re-executes against existing tables/indexes.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, "DELETE FROM schema_migrations WHERE version = 5;"); err != nil {
		_ = rawDB.Close()
		t.Fatalf("delete version 5 from schema_migrations: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("re-open with idempotent 005_peer_bus.sql failed: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	gotPolicy, ok, err := reopened.GetPeerPolicy(ctx, "")
	if err != nil || !ok || gotPolicy != protocol.DefaultPeerPolicy() {
		t.Fatalf("GetPeerPolicy after idempotent migration = (%+v, %v, %v), want default", gotPolicy, ok, err)
	}
	versionsAfter := readAppliedSchemaVersions(t, ctx, dbPath)
	if len(versionsAfter) != 15 || versionsAfter[14] != 15 {
		t.Fatalf("schema_migrations versions after rerun = %v, want [1 2 3 4 5 6 7 8 9 10 11 12 13 14 15]", versionsAfter)
	}
}

func TestPeerStoreMessagesClaimsAndPoliciesCRUD(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "peer-crud.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open WAL store: %v", err)
	}
	defer func() { _ = st.Close() }()

	// Seed project & two sessions so LEFT JOIN enrichment is exercised too.
	proj := protocol.Project{
		ID:            "proj_peer",
		HostID:        "local",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
	}
	if err := st.UpsertProject(ctx, proj); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sessA := protocol.Session{
		ID:         "sess_a",
		ProjectID:  proj.ID,
		WorktreeID: "wt_a",
		HostID:     "local",
		Title:      "Protocol Worker",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	}
	sessB := protocol.Session{
		ID:         "sess_b",
		ProjectID:  proj.ID,
		WorktreeID: "wt_b",
		HostID:     "local",
		Title:      "Config Worker",
		Harness:    protocol.HarnessOMP,
		AccessMode: protocol.AccessAsk,
	}
	if err := st.CreateSession(ctx, sessA); err != nil {
		t.Fatalf("CreateSession A: %v", err)
	}
	if err := st.CreateSession(ctx, sessB); err != nil {
		t.Fatalf("CreateSession B: %v", err)
	}

	t0 := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)

	// 1. PeerMessage validation errors.
	if _, err := st.InsertPeerMessage(ctx, protocol.PeerMessage{
		ProjectID:     proj.ID,
		FromSessionID: sessA.ID,
		Body:          "   ",
	}); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for empty body, got %v", err)
	}
	if _, err := st.InsertPeerMessage(ctx, protocol.PeerMessage{
		ProjectID:     proj.ID,
		FromSessionID: sessA.ID,
		Kind:          protocol.PeerMessageKind("bogus"),
		Body:          "hello",
	}); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for invalid kind, got %v", err)
	}

	// 2. Insert direct message (A -> B), broadcast message (A -> all), and reply (B -> A).
	m1, err := st.InsertPeerMessage(ctx, protocol.PeerMessage{
		ProjectID:     proj.ID,
		FromSessionID: sessA.ID,
		ToSessionID:   sessB.ID,
		Kind:          protocol.PeerMsgQuestion,
		Body:          "Touching config.go?",
		Artifacts:     []string{"internal/config/config.go"},
		HopDepth:      1,
		DeliveredSeq:  10,
		CreatedAt:     t0,
	})
	if err != nil {
		t.Fatalf("InsertPeerMessage m1: %v", err)
	}
	if m1.ID == "" || m1.ReadAt != nil || !m1.CreatedAt.Equal(t0) {
		t.Fatalf("unexpected inserted m1: %+v", m1)
	}

	m2, err := st.InsertPeerMessage(ctx, protocol.PeerMessage{
		ProjectID:     proj.ID,
		FromSessionID: sessA.ID,
		ToSessionID:   "", // broadcast
		Body:          "Protocol contracts frozen",
		CreatedAt:     t0.Add(2 * time.Second),
	})
	if err != nil {
		t.Fatalf("InsertPeerMessage m2 broadcast: %v", err)
	}
	if m2.Kind != protocol.PeerMsgInfo {
		t.Fatalf("expected default kind info on m2, got %q", m2.Kind)
	}

	m3, err := st.InsertPeerMessage(ctx, protocol.PeerMessage{
		ProjectID:     proj.ID,
		FromSessionID: sessB.ID,
		ToSessionID:   sessA.ID,
		Kind:          protocol.PeerMsgAnswer,
		ReplyToID:     m1.ID,
		Body:          "Yes, adding [peer] section.",
		HopDepth:      2,
		CreatedAt:     t0.Add(4 * time.Second),
	})
	if err != nil {
		t.Fatalf("InsertPeerMessage m3 reply: %v", err)
	}

	// GetPeerMessage enriches titles and harness via LEFT JOIN sessions.
	gotM1, ok, err := st.GetPeerMessage(ctx, m1.ID)
	if err != nil || !ok {
		t.Fatalf("GetPeerMessage(m1): ok=%v err=%v", ok, err)
	}
	if gotM1.FromTitle != "Protocol Worker" || gotM1.FromHarness != protocol.HarnessCodex ||
		gotM1.ToTitle != "Config Worker" || gotM1.ToHarness != protocol.HarnessOMP ||
		len(gotM1.Artifacts) != 1 {
		t.Fatalf("GetPeerMessage(m1) mismatch: %+v", gotM1)
	}
	gotM3, ok, err := st.GetPeerMessage(ctx, m3.ID)
	if err != nil || !ok {
		t.Fatalf("GetPeerMessage(m3): ok=%v err=%v", ok, err)
	}
	if gotM3.ToHarness != protocol.HarnessCodex {
		t.Fatalf("GetPeerMessage(m3).ToHarness = %q, want %q", gotM3.ToHarness, protocol.HarnessCodex)
	}

	// ListPeerMessages for sessB includes m1 (direct) + m2 (broadcast from A), newest first.
	forB, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID:  proj.ID,
		SessionID:  sessB.ID,
		UnreadOnly: true,
	})
	if err != nil || len(forB) != 2 || forB[0].ID != m2.ID || forB[1].ID != m1.ID {
		t.Fatalf("ListPeerMessages(sessB unread) = %+v (err=%v), want [m2, m1]", forB, err)
	}

	// ListPeerMessages DirectOnly for sessB returns only m1.
	directB, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID:  proj.ID,
		SessionID:  sessB.ID,
		DirectOnly: true,
	})
	if err != nil || len(directB) != 1 || directB[0].ID != m1.ID {
		t.Fatalf("ListPeerMessages(sessB directOnly) = %+v (err=%v), want [m1]", directB, err)
	}

	// ListPeerMessages IncludeSent expands direct/broadcast inbox with messages authored by sessB.
	forBSent, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID:   proj.ID,
		SessionID:   sessB.ID,
		IncludeSent: true,
	})
	if err != nil || len(forBSent) != 3 {
		t.Fatalf("ListPeerMessages(sessB includeSent) = %+v (err=%v), want 3 messages", forBSent, err)
	}
	seenBSent := map[string]bool{}
	for _, m := range forBSent {
		seenBSent[m.ID] = true
		if m.ID == m2.ID && m.ToHarness != "" {
			t.Fatalf("broadcast message m2 must keep empty ToHarness, got %q", m.ToHarness)
		}
	}
	if !seenBSent[m1.ID] || !seenBSent[m2.ID] || !seenBSent[m3.ID] {
		t.Fatalf("ListPeerMessages(sessB includeSent) missing expected IDs: %+v", seenBSent)
	}

	// DirectOnly remains recipient-only even when IncludeSent is set.
	directBSent, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID:   proj.ID,
		SessionID:   sessB.ID,
		DirectOnly:  true,
		IncludeSent: true,
	})
	if err != nil || len(directBSent) != 1 || directBSent[0].ID != m1.ID {
		t.Fatalf("ListPeerMessages(sessB directOnly+includeSent) = %+v (err=%v), want [m1]", directBSent, err)
	}

	// ListPeerMessages for sessA excludes its own broadcast m2 by default, includes m3.
	forA, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID:  proj.ID,
		SessionID:  sessA.ID,
		UnreadOnly: true,
	})
	if err != nil || len(forA) != 1 || forA[0].ID != m3.ID {
		t.Fatalf("ListPeerMessages(sessA unread) = %+v (err=%v), want [m3]", forA, err)
	}
	// IncludeSent for sessA adds sent direct m1 and own broadcast m2 plus inbox m3.
	forASent, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID:   proj.ID,
		SessionID:   sessA.ID,
		IncludeSent: true,
	})
	if err != nil || len(forASent) != 3 {
		t.Fatalf("ListPeerMessages(sessA includeSent) = %+v (err=%v), want 3 messages", forASent, err)
	}

	// ReplyToID filter finds m3.
	replies, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID: proj.ID,
		ReplyToID: m1.ID,
	})
	if err != nil || len(replies) != 1 || replies[0].ID != m3.ID {
		t.Fatalf("ListPeerMessages(replyTo=m1) = %+v (err=%v), want [m3]", replies, err)
	}

	// Limit works.
	limited, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID: proj.ID,
		Limit:     1,
	})
	if err != nil || len(limited) != 1 || limited[0].ID != m3.ID {
		t.Fatalf("ListPeerMessages(limit=1) = %+v (err=%v), want [m3]", limited, err)
	}

	// CountUnreadPeerMessages.
	cntB, err := st.CountUnreadPeerMessages(ctx, proj.ID, sessB.ID)
	if err != nil || cntB != 2 {
		t.Fatalf("CountUnreadPeerMessages(sessB) = %d (err=%v), want 2", cntB, err)
	}

	// MarkPeerMessagesRead fail-closed when both sessionID and messageIDs are empty.
	if _, err := st.MarkPeerMessagesRead(ctx, proj.ID, "", nil); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams when both sessionID and messageIDs empty, got %v", err)
	}

	// Mark m1 read by explicit ID list.
	marked1, err := st.MarkPeerMessagesRead(ctx, proj.ID, sessB.ID, []string{m1.ID})
	if err != nil || marked1 != 1 {
		t.Fatalf("MarkPeerMessagesRead([m1]) = %d (err=%v), want 1", marked1, err)
	}
	gotM1After, ok, err := st.GetPeerMessage(ctx, m1.ID)
	if err != nil || !ok || gotM1After.ReadAt == nil {
		t.Fatalf("expected m1 ReadAt populated, got %+v (ok=%v err=%v)", gotM1After, ok, err)
	}

	// Mark remaining unread messages for sessB (m2) read by sessionID.
	markedRest, err := st.MarkPeerMessagesRead(ctx, proj.ID, sessB.ID, nil)
	if err != nil || markedRest != 1 {
		t.Fatalf("MarkPeerMessagesRead(sessB all) = %d (err=%v), want 1", markedRest, err)
	}
	cntBAfter, err := st.CountUnreadPeerMessages(ctx, proj.ID, sessB.ID)
	if err != nil || cntBAfter != 0 {
		t.Fatalf("CountUnreadPeerMessages(sessB after mark) = %d (err=%v), want 0", cntBAfter, err)
	}

	// 3. PeerClaims CRUD (upsert, backslash normalization, conflict update preserving ID, release specific & all).
	c1, err := st.UpsertPeerClaim(ctx, protocol.PeerClaim{
		ProjectID: proj.ID,
		SessionID: sessA.ID,
		PathGlob:  `pkg\protocol\**`,
		Note:      "initial note",
		CreatedAt: t0,
	})
	if err != nil {
		t.Fatalf("UpsertPeerClaim c1: %v", err)
	}
	if c1.ID == "" || c1.PathGlob != "pkg/protocol/**" {
		t.Fatalf("unexpected c1: %+v", c1)
	}
	// Upsert same (project, session, path_glob) updates note while preserving row ID.
	c1Updated, err := st.UpsertPeerClaim(ctx, protocol.PeerClaim{
		ProjectID: proj.ID,
		SessionID: sessA.ID,
		PathGlob:  "pkg/protocol/**",
		Note:      "updated note",
		CreatedAt: t0.Add(time.Second),
	})
	if err != nil {
		t.Fatalf("UpsertPeerClaim c1 update: %v", err)
	}
	if c1Updated.ID != c1.ID || c1Updated.Note != "updated note" {
		t.Fatalf("expected conflict upsert to preserve ID and update note: got %+v, prev %+v", c1Updated, c1)
	}

	c2, err := st.UpsertPeerClaim(ctx, protocol.PeerClaim{
		ProjectID: proj.ID,
		SessionID: sessA.ID,
		PathGlob:  "internal/store/**",
		Note:      "store owner",
		CreatedAt: t0.Add(2 * time.Second),
	})
	if err != nil {
		t.Fatalf("UpsertPeerClaim c2: %v", err)
	}
	if _, err := st.UpsertPeerClaim(ctx, protocol.PeerClaim{
		ProjectID: proj.ID,
		SessionID: sessB.ID,
		PathGlob:  "internal/config/**",
		Note:      "config owner",
		CreatedAt: t0.Add(3 * time.Second),
	}); err != nil {
		t.Fatalf("UpsertPeerClaim sessB: %v", err)
	}

	allClaims, err := st.ListPeerClaims(ctx, proj.ID, "")
	if err != nil || len(allClaims) != 3 {
		t.Fatalf("ListPeerClaims(project) = %+v (err=%v), want 3", allClaims, err)
	}
	sessAClaims, err := st.ListPeerClaims(ctx, proj.ID, sessA.ID)
	if err != nil || len(sessAClaims) != 2 || sessAClaims[0].Note != "updated note" || sessAClaims[1].ID != c2.ID {
		t.Fatalf("ListPeerClaims(sessA) = %+v (err=%v)", sessAClaims, err)
	}

	// Release specific path with Windows separator normalization.
	rel1, err := st.ReleasePeerClaims(ctx, proj.ID, sessA.ID, []string{`pkg\protocol\**`})
	if err != nil || rel1 != 1 {
		t.Fatalf("ReleasePeerClaims specific = %d (err=%v), want 1", rel1, err)
	}
	// Release all remaining claims for sessA.
	relAll, err := st.ReleasePeerClaims(ctx, proj.ID, sessA.ID, nil)
	if err != nil || relAll != 1 {
		t.Fatalf("ReleasePeerClaims all = %d (err=%v), want 1", relAll, err)
	}
	// sessB's claim remains untouched.
	remClaims, err := st.ListPeerClaims(ctx, proj.ID, "")
	if err != nil || len(remClaims) != 1 || remClaims[0].SessionID != sessB.ID {
		t.Fatalf("remaining claims = %+v (err=%v), want only sessB", remClaims, err)
	}

	// DeleteSession also cleans up peer_claims for the deleted session.
	if err := st.DeleteSession(ctx, sessB.ID); err != nil {
		t.Fatalf("DeleteSession(sessB): %v", err)
	}
	afterDelClaims, err := st.ListPeerClaims(ctx, proj.ID, "")
	if err != nil || len(afterDelClaims) != 0 {
		t.Fatalf("expected sessB claims cleaned up on DeleteSession, got %+v (err=%v)", afterDelClaims, err)
	}

	// 4. PeerPolicies CRUD (not found, host-level "", project-level override, update, validation failure).
	if _, found, err := st.GetPeerPolicy(ctx, ""); err != nil || found {
		t.Fatalf("expected no host policy initially, got found=%v err=%v", found, err)
	}
	hostPol := protocol.PeerPolicy{
		Policy:          protocol.PeerPolicyAskOnWake,
		Ambient:         protocol.PeerAmbientDelta,
		SteerOnConflict: true,
		MaxHopDepth:     3,
		TokenCap:        512,
		WakeCooldownSec: 10,
	}
	if err := st.UpsertPeerPolicy(ctx, "", hostPol); err != nil {
		t.Fatalf("UpsertPeerPolicy host: %v", err)
	}
	projPol := protocol.PeerPolicy{
		Policy:          protocol.PeerPolicyAutoCollaborate,
		Ambient:         protocol.PeerAmbientOff,
		SteerOnConflict: false,
		MaxHopDepth:     6,
		TokenCap:        800,
		WakeCooldownSec: 0,
	}
	if err := st.UpsertPeerPolicy(ctx, proj.ID, projPol); err != nil {
		t.Fatalf("UpsertPeerPolicy project: %v", err)
	}

	gotHost, okHost, err := st.GetPeerPolicy(ctx, "")
	if err != nil || !okHost || gotHost != hostPol {
		t.Fatalf("GetPeerPolicy('') = (%+v, %v, %v), want %+v", gotHost, okHost, err, hostPol)
	}
	gotProj, okProj, err := st.GetPeerPolicy(ctx, proj.ID)
	if err != nil || !okProj || gotProj != projPol {
		t.Fatalf("GetPeerPolicy(proj) = (%+v, %v, %v), want %+v", gotProj, okProj, err, projPol)
	}

	// Update existing project policy.
	projPol.MaxHopDepth = 2
	if err := st.UpsertPeerPolicy(ctx, proj.ID, projPol); err != nil {
		t.Fatalf("UpsertPeerPolicy update: %v", err)
	}
	gotProj2, okProj2, err := st.GetPeerPolicy(ctx, proj.ID)
	if err != nil || !okProj2 || gotProj2.MaxHopDepth != 2 {
		t.Fatalf("GetPeerPolicy after update = (%+v, %v, %v)", gotProj2, okProj2, err)
	}

	// Legacy row omitting steer_on_conflict inherits default true on decode.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db for legacy policy row: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `
		INSERT INTO peer_policies (project_id, policy_json, updated_at_ms)
		VALUES (?, ?, ?)
		ON CONFLICT(project_id) DO UPDATE SET policy_json = excluded.policy_json
	`, "proj_legacy", `{"policy":"ask_on_wake","ambient":"delta","max_hop_depth":4,"token_cap":400,"wake_cooldown_sec":5}`, time.Now().UTC().UnixMilli()); err != nil {
		_ = rawDB.Close()
		t.Fatalf("insert legacy peer_policies row: %v", err)
	}
	_ = rawDB.Close()
	gotLegacy, okLegacy, err := st.GetPeerPolicy(ctx, "proj_legacy")
	if err != nil || !okLegacy || gotLegacy.Policy != protocol.PeerPolicyAskOnWake || !gotLegacy.SteerOnConflict {
		t.Fatalf("GetPeerPolicy(proj_legacy) = (%+v, %v, %v), want SteerOnConflict=true", gotLegacy, okLegacy, err)
	}

	// Invalid policy rejected before persistence.
	badPol := protocol.DefaultPeerPolicy()
	badPol.MaxHopDepth = 99
	if err := st.UpsertPeerPolicy(ctx, proj.ID, badPol); !protocol.IsErrorCode(err, protocol.ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams for invalid policy, got %v", err)
	}
}

func TestPeerStoreUpdatePeerMessageDeliveredSeq(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "peer-delivered-seq.db")

	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	inserted, err := st.InsertPeerMessage(ctx, protocol.PeerMessage{
		ProjectID:     "proj_seq",
		FromSessionID: "sess_from",
		ToSessionID:   "sess_to",
		Kind:          protocol.PeerMsgInfo,
		Body:          "persisted delivered_seq test",
	})
	if err != nil {
		t.Fatalf("InsertPeerMessage: %v", err)
	}
	if inserted.DeliveredSeq != 0 {
		t.Fatalf("initial DeliveredSeq = %d, want 0", inserted.DeliveredSeq)
	}

	// Empty ID or zero seq are clean no-ops.
	if err := st.UpdatePeerMessageDeliveredSeq(ctx, "", 10); err != nil {
		t.Fatalf("UpdatePeerMessageDeliveredSeq empty id: %v", err)
	}
	if err := st.UpdatePeerMessageDeliveredSeq(ctx, inserted.ID, 0); err != nil {
		t.Fatalf("UpdatePeerMessageDeliveredSeq zero seq: %v", err)
	}

	// First non-zero update persists delivered_seq.
	if err := st.UpdatePeerMessageDeliveredSeq(ctx, inserted.ID, 42); err != nil {
		t.Fatalf("UpdatePeerMessageDeliveredSeq(42): %v", err)
	}
	got, ok, err := st.GetPeerMessage(ctx, inserted.ID)
	if err != nil || !ok || got.DeliveredSeq != 42 {
		t.Fatalf("GetPeerMessage after update = (%+v, ok=%v, err=%v), want DeliveredSeq=42", got, ok, err)
	}
	listed, err := st.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID: "proj_seq",
		SessionID: "sess_to",
	})
	if err != nil || len(listed) != 1 || listed[0].DeliveredSeq != 42 {
		t.Fatalf("ListPeerMessages after update = (%+v, err=%v), want 1 message with DeliveredSeq=42", listed, err)
	}

	// Subsequent update must NOT overwrite non-zero delivered_seq.
	if err := st.UpdatePeerMessageDeliveredSeq(ctx, inserted.ID, 99); err != nil {
		t.Fatalf("UpdatePeerMessageDeliveredSeq(99): %v", err)
	}
	got2, ok, err := st.GetPeerMessage(ctx, inserted.ID)
	if err != nil || !ok || got2.DeliveredSeq != 42 {
		t.Fatalf("GetPeerMessage after second update = (%+v, ok=%v, err=%v), want DeliveredSeq unchanged at 42", got2, ok, err)
	}
}
