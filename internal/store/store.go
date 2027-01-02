// Package store implements the zero-CGo SQLite event-sourced persistence layer
// for skeind (projects, worktrees, sessions, monotonic event log, structured
// session/project memories, and SHA-256 hashed remote pairing tokens).
package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/xinghe98/skein/internal/transport/pairmodel"
	"github.com/xinghe98/skein/pkg/protocol"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type migrationFile struct {
	version int
	name    string
	sql     string
}

// loadMigrations discovers migrations/*.sql from fsys, parses their numeric leading
// version prefix (e.g. 001_init.sql -> 1, 002_lineage_index.sql -> 2), rejects
// duplicate version numbers, and returns them sorted in ascending version order.
func loadMigrations(fsys fs.FS) ([]migrationFile, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, fmt.Errorf("store: read embedded migrations dir: %w", err)
	}

	seenVersions := make(map[int]string, len(entries))
	migrations := make([]migrationFile, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		prefix, _, ok := strings.Cut(name, "_")
		if !ok || prefix == "" {
			return nil, fmt.Errorf("store: invalid migration filename %q (expected NNN_name.sql)", name)
		}
		ver, err := strconv.Atoi(prefix)
		if err != nil || ver <= 0 {
			return nil, fmt.Errorf("store: invalid migration version prefix in %q", name)
		}
		if prev, dup := seenVersions[ver]; dup {
			return nil, fmt.Errorf("store: duplicate migration version %d (%q and %q)", ver, prev, name)
		}
		seenVersions[ver] = name

		raw, err := fs.ReadFile(fsys, path.Join("migrations", name))
		if err != nil {
			return nil, fmt.Errorf("store: read migration %q: %w", name, err)
		}
		migrations = append(migrations, migrationFile{
			version: ver,
			name:    name,
			sql:     string(raw),
		})
	}

	sort.Slice(migrations, func(i, j int) bool {
		if migrations[i].version != migrations[j].version {
			return migrations[i].version < migrations[j].version
		}
		return migrations[i].name < migrations[j].name
	})
	return migrations, nil
}

const (
	defaultReplayLimit          = 500
	defaultReplayMaxBytes       = 4 << 20 // 4 MiB serialized payload budget per ReplayEvents page
	replayEnvelopeOverheadBytes = 256
	maxSummaryRunes             = 160
)

// PairedClient aliases pairmodel.PairedClient so *Store directly satisfies
// transport.PairedTokenStore without cross-layer heavy dependencies.
type PairedClient = pairmodel.PairedClient

var _ pairmodel.Store = (*Store)(nil)

// MemoryEntry represents a structured memory record exclusively owned by skeind.
type MemoryEntry struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	SessionID string    `json:"session_id,omitempty"`
	Scope     string    `json:"scope"`
	Key       string    `json:"key"`
	Content   string    `json:"content"`
	Tags      []string  `json:"tags,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store manages read/write SQLite pools and monotonic global event sequence numbers.
type Store struct {
	writeDB         *sql.DB
	readDB          *sql.DB
	currentSeq      atomic.Uint64
	replayMaxBytes  atomic.Int64
	pricingMu       sync.RWMutex
	pricingResolver protocol.PricingResolver
}

// SetPricingResolver configures an optional dynamic model pricing resolver
// (typically backed by synced online pricing catalogs) used by RecordUsage and
// QueryUsageSummary when harness-reported USD cost is absent.
func (s *Store) SetPricingResolver(r protocol.PricingResolver) {
	if s == nil {
		return
	}
	s.pricingMu.Lock()
	s.pricingResolver = r
	s.pricingMu.Unlock()
}

// PricingResolver returns the active dynamic model pricing resolver, if any.
func (s *Store) PricingResolver() protocol.PricingResolver {
	if s == nil {
		return nil
	}
	s.pricingMu.RLock()
	r := s.pricingResolver
	s.pricingMu.RUnlock()
	return r
}

// Open opens or initializes the SQLite database at dbPath (supporting ":memory:"
// for isolated unit tests and WAL-backed file paths for production).
func Open(ctx context.Context, dbPath string) (*Store, error) {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" {
		return nil, errors.New("store: dbPath must not be empty")
	}

	isMemory := trimmed == ":memory:" || strings.HasPrefix(trimmed, "file::memory:")
	if isMemory {
		dsn := ":memory:?_foreign_keys=on&_busy_timeout=5000&_synchronous=NORMAL"
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, fmt.Errorf("store: open in-memory sqlite: %w", err)
		}
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)

		if err := applyPragmas(ctx, db, false); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := migrate(ctx, db); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := backfillUsageFromEvents(ctx, db); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := backfillLastTurnHarness(ctx, db); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := backfillUsedHarnesses(ctx, db); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := backfillLastCompletedAt(ctx, db); err != nil {
			_ = db.Close()
			return nil, err
		}
		s := &Store{
			writeDB: db,
			readDB:  db,
		}
		s.replayMaxBytes.Store(defaultReplayMaxBytes)
		if err := s.compactSupersededSnapshots(ctx); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := s.compactHistoricalStreamingEvents(ctx); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := s.loadInitialSeq(ctx); err != nil {
			_ = db.Close()
			return nil, err
		}
		return s, nil
	}

	cleanPath := trimmed
	if !strings.HasPrefix(trimmed, "file:") {
		cleanPath = filepath.Clean(trimmed)
		if dir := filepath.Dir(cleanPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return nil, fmt.Errorf("store: create db directory %q: %w", dir, err)
			}
		}
	}

	writeDSN := appendDSNParams(cleanPath, "_journal_mode=WAL&_synchronous=NORMAL&_foreign_keys=on&_busy_timeout=5000")
	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("store: open writeDB %q: %w", cleanPath, err)
	}
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)

	if err := applyPragmas(ctx, writeDB, true); err != nil {
		_ = writeDB.Close()
		return nil, err
	}
	if err := migrate(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, err
	}
	if err := backfillUsageFromEvents(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, err
	}
	if err := backfillLastTurnHarness(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, err
	}
	if err := backfillUsedHarnesses(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, err
	}
	if err := backfillLastCompletedAt(ctx, writeDB); err != nil {
		_ = writeDB.Close()
		return nil, err
	}

	readDSN := appendDSNParams(cleanPath, "_journal_mode=WAL&_synchronous=NORMAL&_foreign_keys=on&_busy_timeout=5000&_query_only=on")
	readDB, err := sql.Open("sqlite", readDSN)
	if err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("store: open readDB %q: %w", cleanPath, err)
	}
	readDB.SetMaxOpenConns(4)
	readDB.SetMaxIdleConns(4)

	if err := applyPragmas(ctx, readDB, false); err != nil {
		_ = readDB.Close()
		_ = writeDB.Close()
		return nil, err
	}

	s := &Store{
		writeDB: writeDB,
		readDB:  readDB,
	}
	s.replayMaxBytes.Store(defaultReplayMaxBytes)
	if err := s.compactSupersededSnapshots(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.compactHistoricalStreamingEvents(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	if err := s.loadInitialSeq(ctx); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func appendDSNParams(base, params string) string {
	if strings.Contains(base, "?") {
		return base + "&" + params
	}
	return base + "?" + params
}

func applyPragmas(ctx context.Context, db *sql.DB, enableWAL bool) error {
	if enableWAL {
		var mode string
		if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL;").Scan(&mode); err != nil {
			return fmt.Errorf("store: set PRAGMA journal_mode=WAL: %w", err)
		}
	}
	stmts := []string{
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("store: exec %q: %w", stmt, err)
		}
	}
	return nil
}

func parseMigrationVersion(filename string) (int, error) {
	prefix, _, ok := strings.Cut(filename, "_")
	if !ok || prefix == "" {
		return 0, fmt.Errorf("store: invalid migration filename %q (expected NNN_name.sql)", filename)
	}
	ver, err := strconv.Atoi(prefix)
	if err != nil || ver <= 0 {
		return 0, fmt.Errorf("store: invalid migration version in %q", filename)
	}
	return ver, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version       INTEGER PRIMARY KEY,
		applied_at_ms INTEGER NOT NULL
	);`); err != nil {
		return fmt.Errorf("store: bootstrap schema_migrations: %w", err)
	}

	migrations, err := loadMigrations(migrationsFS)
	if err != nil {
		return err
	}

	applied, err := loadAppliedMigrationVersions(ctx, db)
	if err != nil {
		return err
	}

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}

		skipDDL := false
		if table, col, isAddCol := parseSingleAddColumn(m.sql); isAddCol {
			hasCol, err := tableHasColumn(ctx, db, table, col)
			if err != nil {
				return fmt.Errorf("store: inspect %s columns for %s: %w", table, m.name, err)
			}
			skipDDL = hasCol
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("store: begin migration v%d (%s) tx: %w", m.version, m.name, err)
		}
		if !skipDDL {
			if _, err := tx.ExecContext(ctx, m.sql); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("store: apply %s: %w", m.name, err)
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version, applied_at_ms) VALUES (?, ?)", m.version, time.Now().UTC().UnixMilli()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: record migration v%d (%s): %w", m.version, m.name, err)
		}
		if err := tx.Commit(); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: commit migration v%d (%s): %w", m.version, m.name, err)
		}
		applied[m.version] = true
	}

	return nil
}

func loadAppliedMigrationVersions(ctx context.Context, db *sql.DB) (map[int]bool, error) {
	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("store: list schema_migrations: %w", err)
	}
	defer rows.Close()
	applied := make(map[int]bool)
	for rows.Next() {
		var ver int
		if err := rows.Scan(&ver); err != nil {
			return nil, fmt.Errorf("store: scan schema_migrations version: %w", err)
		}
		applied[ver] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate schema_migrations: %w", err)
	}
	return applied, nil
}

func parseSingleAddColumn(rawSQL string) (table, column string, ok bool) {
	var b strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(rawSQL, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		b.WriteString(trimmed)
		b.WriteByte(' ')
	}
	cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(b.String()), ";"))
	if cleaned == "" || strings.Contains(cleaned, ";") {
		return "", "", false
	}
	fields := strings.Fields(cleaned)
	if len(fields) < 5 ||
		!strings.EqualFold(fields[0], "ALTER") ||
		!strings.EqualFold(fields[1], "TABLE") ||
		!strings.EqualFold(fields[3], "ADD") {
		return "", "", false
	}
	tbl := unquoteSQLIdent(fields[2])
	var col string
	if strings.EqualFold(fields[4], "COLUMN") {
		if len(fields) < 6 {
			return "", "", false
		}
		col = unquoteSQLIdent(fields[5])
	} else {
		col = unquoteSQLIdent(fields[4])
	}
	if !isSafeSQLIdent(tbl) || !isSafeSQLIdent(col) {
		return "", "", false
	}
	return tbl, col, true
}

func unquoteSQLIdent(s string) string {
	return strings.Trim(s, "\"`[]")
}

func isSafeSQLIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

func tableHasColumn(ctx context.Context, db *sql.DB, table, column string) (bool, error) {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s);", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return false, err
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) loadInitialSeq(ctx context.Context) error {
	var maxSeq uint64
	if err := s.writeDB.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM session_events").Scan(&maxSeq); err != nil {
		return fmt.Errorf("store: query max(seq): %w", err)
	}
	var seqTableVal uint64
	err := s.writeDB.QueryRowContext(ctx, "SELECT COALESCE(seq, 0) FROM sqlite_sequence WHERE name = 'session_events'").Scan(&seqTableVal)
	if err == nil && seqTableVal > maxSeq {
		maxSeq = seqTableVal
	}
	s.currentSeq.Store(maxSeq)
	return nil
}

func (s *Store) advanceCurrentSeq(seq uint64) {
	for {
		cur := s.currentSeq.Load()
		if seq <= cur {
			return
		}
		if s.currentSeq.CompareAndSwap(cur, seq) {
			return
		}
	}
}

// Close closes both read and write SQLite pools.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	var errs []error
	if s.readDB != nil && s.readDB != s.writeDB {
		if err := s.readDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if s.writeDB != nil {
		if err := s.writeDB.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// CurrentSeq returns the highest committed global event sequence number.
func (s *Store) CurrentSeq() uint64 {
	return s.currentSeq.Load()
}

// SetReplayMaxBytesForTest overrides the per-response byte budget used by ReplayEvents.
// Passing a value <= 0 restores defaultReplayMaxBytes.
func (s *Store) SetReplayMaxBytesForTest(maxBytes int) {
	if maxBytes <= 0 {
		s.replayMaxBytes.Store(defaultReplayMaxBytes)
		return
	}
	s.replayMaxBytes.Store(int64(maxBytes))
}

func isSupersededSnapshotEvent(typ protocol.EventType) bool {
	switch typ {
	case protocol.EventDiffUpdated,
		protocol.EventPeerPresenceUpdated,
		protocol.EventPeerOverlapUpdated:
		return true
	default:
		return false
	}
}

// backfillLastCompletedAt populates sessions.last_completed_at_ms once for existing
// sessions that already have recorded events (last_seq > 0) after upgrading to schema v15.
func backfillLastCompletedAt(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `
		SELECT id
		FROM sessions
		WHERE last_completed_at_ms = 0 AND last_seq > 0
	`)
	if err != nil {
		return fmt.Errorf("store: query sessions for last_completed_at backfill: %w", err)
	}
	var todo []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return fmt.Errorf("store: scan session for last_completed_at backfill: %w", err)
		}
		todo = append(todo, id)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("store: iterate sessions for last_completed_at backfill: %w", err)
	}
	_ = rows.Close()
	if len(todo) == 0 {
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin last_completed_at backfill tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, id := range todo {
		evRows, qErr := tx.QueryContext(ctx, `
			SELECT created_at_ms, payload_json
			FROM session_events
			WHERE session_id = ? AND event_type = ?
			ORDER BY seq DESC
		`, id, string(protocol.EventTurnCompleted))
		if qErr != nil {
			return fmt.Errorf("store: query turn.completed events for %q backfill: %w", id, qErr)
		}
		var completedMs int64
		for evRows.Next() {
			var tsMs int64
			var payloadJSON string
			if scanErr := evRows.Scan(&tsMs, &payloadJSON); scanErr != nil {
				_ = evRows.Close()
				return fmt.Errorf("store: scan turn.completed event for %q backfill: %w", id, scanErr)
			}
			var tc struct {
				StopReason string `json:"stop_reason"`
			}
			if json.Unmarshal([]byte(payloadJSON), &tc) == nil && strings.EqualFold(strings.TrimSpace(tc.StopReason), "error") {
				continue
			}
			if tsMs > 0 {
				completedMs = tsMs
				break
			}
		}
		if iterErr := evRows.Err(); iterErr != nil {
			_ = evRows.Close()
			return fmt.Errorf("store: iterate turn.completed events for %q backfill: %w", id, iterErr)
		}
		_ = evRows.Close()
		if completedMs > 0 {
			if _, uErr := tx.ExecContext(ctx, `UPDATE sessions SET last_completed_at_ms = ? WHERE id = ?`, completedMs, id); uErr != nil {
				return fmt.Errorf("store: backfill last_completed_at_ms for %q: %w", id, uErr)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit last_completed_at backfill: %w", err)
	}
	return nil
}

// compactSupersededSnapshots removes older superseded pure latest-state snapshot rows
// from session_events, keeping only the MAX(seq) row per (session_id, event_type).
func (s *Store) compactSupersededSnapshots(ctx context.Context) error {
	_, err := s.writeDB.ExecContext(ctx, `
		DELETE FROM session_events
		WHERE event_type IN (?, ?, ?)
		  AND seq NOT IN (
		      SELECT MAX(seq)
		      FROM session_events
		      WHERE event_type IN (?, ?, ?)
		      GROUP BY session_id, event_type
		  )
	`,
		string(protocol.EventDiffUpdated),
		string(protocol.EventPeerPresenceUpdated),
		string(protocol.EventPeerOverlapUpdated),
		string(protocol.EventDiffUpdated),
		string(protocol.EventPeerPresenceUpdated),
		string(protocol.EventPeerOverlapUpdated),
	)
	if err != nil {
		return fmt.Errorf("store: compact superseded snapshot events: %w", err)
	}
	return nil
}

// ProjectIconState holds the persisted normalized project logo icon and probe cache metadata.
type ProjectIconState struct {
	IconPNGBase64     string
	IconHash          string
	IconSource        string
	IconSourceMtimeMs int64
	IconProbedAtMs    int64
}

// UpsertProject inserts or updates a tracked workspace project.
// Existing cached project icon columns are preserved when the incoming Project
// does not specify new icon fields.
func (s *Store) UpsertProject(ctx context.Context, p protocol.Project) error {
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.RootPath) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project id and root_path are required", nil)
	}
	kind := p.WorkspaceKind
	if kind == "" {
		kind = protocol.WorkspaceKindGit
	} else if !kind.Valid() {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid workspace_kind %q", kind), map[string]any{"workspace_kind": string(kind)})
	}

	now := time.Now().UTC()
	createdMs := now.UnixMilli()
	if !p.CreatedAt.IsZero() {
		createdMs = p.CreatedAt.UTC().UnixMilli()
	}
	updatedMs := now.UnixMilli()
	if !p.UpdatedAt.IsZero() {
		updatedMs = p.UpdatedAt.UTC().UnixMilli()
	}
	branch := strings.TrimSpace(p.DefaultBranch)
	if kind == protocol.WorkspaceKindFolder {
		branch = ""
	} else if branch == "" {
		branch = "main"
	}

	sortOrder := p.SortOrder
	if sortOrder < 0 {
		sortOrder = 0
	}

	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO projects (
			id, host_id, name, root_path, default_branch,
			workspace_kind,
			icon_png_base64, icon_hash, icon_source,
			sort_order,
			created_at_ms, updated_at_ms
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			host_id         = excluded.host_id,
			name            = excluded.name,
			root_path       = excluded.root_path,
			default_branch  = excluded.default_branch,
			workspace_kind  = excluded.workspace_kind,
			icon_png_base64 = CASE WHEN excluded.icon_hash != '' THEN excluded.icon_png_base64 ELSE projects.icon_png_base64 END,
			icon_hash       = CASE WHEN excluded.icon_hash != '' THEN excluded.icon_hash ELSE projects.icon_hash END,
			icon_source     = CASE WHEN excluded.icon_hash != '' THEN excluded.icon_source ELSE projects.icon_source END,
			sort_order      = CASE WHEN excluded.sort_order > 0 THEN excluded.sort_order ELSE projects.sort_order END,
			updated_at_ms   = excluded.updated_at_ms
	`, p.ID, p.HostID, p.Name, p.RootPath, branch,
		string(kind),
		p.IconPNGBase64, p.IconHash, p.IconSource, sortOrder, createdMs, updatedMs)
	if err != nil {
		return fmt.Errorf("store: upsert project %q: %w", p.ID, err)
	}
	return nil
}

// GetProjectIconState fetches the persisted icon payload and probe cache metadata for projectID.
func (s *Store) GetProjectIconState(ctx context.Context, projectID string) (ProjectIconState, error) {
	var st ProjectIconState
	err := s.readDB.QueryRowContext(ctx, `
		SELECT icon_png_base64, icon_hash, icon_source, icon_source_mtime_ms, icon_probed_at_ms
		FROM projects WHERE id = ?
	`, projectID).Scan(&st.IconPNGBase64, &st.IconHash, &st.IconSource, &st.IconSourceMtimeMs, &st.IconProbedAtMs)
	if errors.Is(err, sql.ErrNoRows) {
		return st, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "project not found", map[string]any{"project_id": projectID})
	}
	if err != nil {
		return st, fmt.Errorf("store: get project icon state %q: %w", projectID, err)
	}
	return st, nil
}

// UpdateProjectIcon atomically persists the project's detected icon and probe metadata
// without modifying projects.updated_at_ms so sidebar ordering remains stable.
func (s *Store) UpdateProjectIcon(ctx context.Context, projectID string, st ProjectIconState) error {
	if strings.TrimSpace(projectID) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "project_id is required", nil)
	}
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE projects
		SET icon_png_base64 = ?,
			icon_hash = ?,
			icon_source = ?,
			icon_source_mtime_ms = ?,
			icon_probed_at_ms = ?
		WHERE id = ?
	`, st.IconPNGBase64, st.IconHash, st.IconSource, st.IconSourceMtimeMs, st.IconProbedAtMs, projectID)
	if err != nil {
		return fmt.Errorf("store: update project icon %q: %w", projectID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "project not found", map[string]any{"project_id": projectID})
	}
	return nil
}

// GetProject fetches a single project by ID.
func (s *Store) GetProject(ctx context.Context, projectID string) (protocol.Project, error) {
	var (
		p                    protocol.Project
		wsKind               string
		createdMs, updatedMs int64
	)
	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, host_id, name, root_path, default_branch, workspace_kind,
		       icon_png_base64, icon_hash, icon_source, sort_order, created_at_ms, updated_at_ms
		FROM projects WHERE id = ?
	`, projectID).Scan(
		&p.ID, &p.HostID, &p.Name, &p.RootPath, &p.DefaultBranch, &wsKind,
		&p.IconPNGBase64, &p.IconHash, &p.IconSource, &p.SortOrder, &createdMs, &updatedMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return p, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "project not found", map[string]any{"project_id": projectID})
	}
	if err != nil {
		return p, fmt.Errorf("store: get project %q: %w", projectID, err)
	}
	p.WorkspaceKind = normalizeStoredWorkspaceKind(wsKind)
	p.CreatedAt = time.UnixMilli(createdMs).UTC()
	p.UpdatedAt = time.UnixMilli(updatedMs).UTC()
	return p, nil
}

// ListProjects lists all tracked projects ordered by manual sort_order when set,
// falling back to most recently updated and name.
func (s *Store) ListProjects(ctx context.Context) ([]protocol.Project, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, host_id, name, root_path, default_branch, workspace_kind,
		       icon_png_base64, icon_hash, icon_source, sort_order, created_at_ms, updated_at_ms
		FROM projects
		ORDER BY CASE WHEN sort_order > 0 THEN 0 ELSE 1 END ASC, sort_order ASC, updated_at_ms DESC, name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list projects: %w", err)
	}
	defer rows.Close()

	out := []protocol.Project{}
	for rows.Next() {
		var (
			p                    protocol.Project
			wsKind               string
			createdMs, updatedMs int64
		)
		if err := rows.Scan(
			&p.ID, &p.HostID, &p.Name, &p.RootPath, &p.DefaultBranch, &wsKind,
			&p.IconPNGBase64, &p.IconHash, &p.IconSource, &p.SortOrder, &createdMs, &updatedMs,
		); err != nil {
			return nil, fmt.Errorf("store: scan project: %w", err)
		}
		p.WorkspaceKind = normalizeStoredWorkspaceKind(wsKind)
		p.CreatedAt = time.UnixMilli(createdMs).UTC()
		p.UpdatedAt = time.UnixMilli(updatedMs).UTC()
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate projects: %w", err)
	}
	return out, nil
}

// ReorderProjects atomically assigns contiguous 1-based sort_order values to all
// tracked projects so explicit manual project order persists across restarts and
// clients. Unknown/duplicate IDs in orderedIDs are ignored, and any existing
// projects omitted from orderedIDs are appended in their previous order.
// projects.updated_at_ms is intentionally left untouched.
func (s *Store) ReorderProjects(ctx context.Context, orderedIDs []string) ([]protocol.Project, error) {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin reorder projects tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `
		SELECT id
		FROM projects
		ORDER BY CASE WHEN sort_order > 0 THEN 0 ELSE 1 END ASC, sort_order ASC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list projects for reorder: %w", err)
	}
	existingOrder := make([]string, 0)
	existingSet := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("store: scan project id for reorder: %w", err)
		}
		existingOrder = append(existingOrder, id)
		existingSet[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("store: iterate project ids for reorder: %w", err)
	}
	_ = rows.Close()

	if len(existingOrder) == 0 {
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("store: commit empty reorder projects tx: %w", err)
		}
		return []protocol.Project{}, nil
	}

	finalOrder := make([]string, 0, len(existingOrder))
	seen := make(map[string]struct{}, len(existingOrder))
	for _, raw := range orderedIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := existingSet[id]; !ok {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		finalOrder = append(finalOrder, id)
	}
	for _, id := range existingOrder {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		finalOrder = append(finalOrder, id)
	}

	for idx, id := range finalOrder {
		if _, err := tx.ExecContext(ctx, `UPDATE projects SET sort_order = ? WHERE id = ?`, idx+1, id); err != nil {
			return nil, fmt.Errorf("store: update project sort_order %q: %w", id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("store: commit reorder projects tx: %w", err)
	}
	return s.ListProjects(ctx)
}

func normalizeStoredWorkspaceKind(raw string) protocol.WorkspaceKind {
	k := protocol.WorkspaceKind(strings.TrimSpace(raw))
	if k.Valid() {
		return k
	}
	return protocol.WorkspaceKindGit
}

// DeleteProject removes a project (cascading to its worktrees, sessions, and events).
func (s *Store) DeleteProject(ctx context.Context, projectID string) error {
	res, err := s.writeDB.ExecContext(ctx, "DELETE FROM projects WHERE id = ?", projectID)
	if err != nil {
		return fmt.Errorf("store: delete project %q: %w", projectID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrProjectNotFound, "project not found", map[string]any{"project_id": projectID})
	}
	return nil
}

// UpsertWorktree inserts or updates a Git worktree record.
func (s *Store) UpsertWorktree(ctx context.Context, wt protocol.WorktreeInfo) error {
	if strings.TrimSpace(wt.ID) == "" || strings.TrimSpace(wt.ProjectID) == "" || strings.TrimSpace(wt.Path) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "worktree id, project_id, and path are required", nil)
	}
	updatedMs := time.Now().UTC().UnixMilli()
	if !wt.UpdatedAt.IsZero() {
		updatedMs = wt.UpdatedAt.UTC().UnixMilli()
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO worktrees (
			id, project_id, name, path, branch, base_branch, head_commit,
			additions, deletions, changed_files, is_main, dirty, updated_at_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			project_id    = excluded.project_id,
			name          = excluded.name,
			path          = excluded.path,
			branch        = excluded.branch,
			base_branch   = excluded.base_branch,
			head_commit   = excluded.head_commit,
			additions     = excluded.additions,
			deletions     = excluded.deletions,
			changed_files = excluded.changed_files,
			is_main       = excluded.is_main,
			dirty         = excluded.dirty,
			updated_at_ms = excluded.updated_at_ms
	`, wt.ID, wt.ProjectID, wt.Name, wt.Path, wt.Branch, wt.BaseBranch, wt.HeadCommit,
		wt.Additions, wt.Deletions, wt.ChangedFiles, boolToInt(wt.IsMain), boolToInt(wt.Dirty), updatedMs)
	if err != nil {
		return fmt.Errorf("store: upsert worktree %q: %w", wt.ID, err)
	}
	return nil
}

// GetWorktree fetches a single worktree by ID.
func (s *Store) GetWorktree(ctx context.Context, worktreeID string) (protocol.WorktreeInfo, error) {
	var wt protocol.WorktreeInfo
	var isMain, dirty int
	var updatedMs int64
	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, project_id, name, path, branch, base_branch, head_commit,
		       additions, deletions, changed_files, is_main, dirty, updated_at_ms
		FROM worktrees WHERE id = ?
	`, worktreeID).Scan(
		&wt.ID, &wt.ProjectID, &wt.Name, &wt.Path, &wt.Branch, &wt.BaseBranch, &wt.HeadCommit,
		&wt.Additions, &wt.Deletions, &wt.ChangedFiles, &isMain, &dirty, &updatedMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return wt, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "worktree not found", map[string]any{"worktree_id": worktreeID})
	}
	if err != nil {
		return wt, fmt.Errorf("store: get worktree %q: %w", worktreeID, err)
	}
	wt.IsMain = isMain != 0
	wt.Dirty = dirty != 0
	wt.UpdatedAt = time.UnixMilli(updatedMs).UTC()
	return wt, nil
}

// ListWorktrees returns all worktrees belonging to projectID (main worktree first).
func (s *Store) ListWorktrees(ctx context.Context, projectID string) ([]protocol.WorktreeInfo, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, project_id, name, path, branch, base_branch, head_commit,
		       additions, deletions, changed_files, is_main, dirty, updated_at_ms
		FROM worktrees
		WHERE project_id = ?
		ORDER BY is_main DESC, updated_at_ms DESC, name ASC
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: list worktrees for %q: %w", projectID, err)
	}
	defer rows.Close()

	out := []protocol.WorktreeInfo{}
	for rows.Next() {
		var wt protocol.WorktreeInfo
		var isMain, dirty int
		var updatedMs int64
		if err := rows.Scan(
			&wt.ID, &wt.ProjectID, &wt.Name, &wt.Path, &wt.Branch, &wt.BaseBranch, &wt.HeadCommit,
			&wt.Additions, &wt.Deletions, &wt.ChangedFiles, &isMain, &dirty, &updatedMs,
		); err != nil {
			return nil, fmt.Errorf("store: scan worktree: %w", err)
		}
		wt.IsMain = isMain != 0
		wt.Dirty = dirty != 0
		wt.UpdatedAt = time.UnixMilli(updatedMs).UTC()
		out = append(out, wt)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate worktrees: %w", err)
	}
	return out, nil
}

// DeleteWorktree deletes a worktree metadata record by ID.
func (s *Store) DeleteWorktree(ctx context.Context, worktreeID string) error {
	res, err := s.writeDB.ExecContext(ctx, "DELETE FROM worktrees WHERE id = ?", worktreeID)
	if err != nil {
		return fmt.Errorf("store: delete worktree %q: %w", worktreeID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrWorktreeNotFound, "worktree not found", map[string]any{"worktree_id": worktreeID})
	}
	return nil
}

// CreateSession inserts a new orchestrated conversation session.
func (s *Store) CreateSession(ctx context.Context, sess protocol.Session) error {
	if strings.TrimSpace(sess.ID) == "" || strings.TrimSpace(sess.ProjectID) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session id and project_id are required", nil)
	}
	capsBytes, err := json.Marshal(sess.Capabilities)
	if err != nil {
		return fmt.Errorf("store: marshal session capabilities: %w", err)
	}
	sourceCtxJSON, err := marshalSourceContext(sess.SourceContext)
	if err != nil {
		return fmt.Errorf("store: marshal session source_context: %w", err)
	}
	now := time.Now().UTC()
	createdMs := now.UnixMilli()
	if !sess.CreatedAt.IsZero() {
		createdMs = sess.CreatedAt.UTC().UnixMilli()
	}
	updatedMs := now.UnixMilli()
	if !sess.UpdatedAt.IsZero() {
		updatedMs = sess.UpdatedAt.UTC().UnixMilli()
	}
	var lastCompletedMs int64
	if sess.LastCompletedAt != nil && !sess.LastCompletedAt.IsZero() {
		lastCompletedMs = sess.LastCompletedAt.UTC().UnixMilli()
	}
	accessMode := sess.AccessMode
	if accessMode == "" {
		accessMode = protocol.AccessFullAuto
	}
	status := sess.Status
	if status == "" {
		status = protocol.SessionIdle
	}

	usedHarnessesJSON := marshalUsedHarnesses(mergeUsedHarnesses(sess.UsedHarnesses, sess.LastTurnHarness))
	parentSessionID := strings.TrimSpace(sess.ParentSessionID)

	_, err = s.writeDB.ExecContext(ctx, `
		INSERT INTO sessions (
			id, project_id, worktree_id, host_id, parent_session_id,
			role, ephemeral,
			title, harness, last_turn_harness, used_harnesses_json, model, reasoning_effort, access_mode, status, capabilities_json,
			source_context_json,
			last_seq, unread_approvals, unread, muted, pinned, additions, deletions,
			created_at_ms, updated_at_ms, last_completed_at_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, sess.ID, sess.ProjectID, sess.WorktreeID, sess.HostID, parentSessionID,
		protocol.NormalizeRoleName(sess.Role), boolToInt(sess.Ephemeral),
		sess.Title, string(sess.Harness), strings.TrimSpace(string(sess.LastTurnHarness)), usedHarnessesJSON, sess.Model, sess.ReasoningEffort, string(accessMode), string(status), string(capsBytes),
		sourceCtxJSON,
		sess.LastSeq, sess.UnreadApprovals, boolToInt(sess.Unread), boolToInt(sess.Muted), boolToInt(sess.Pinned), sess.Additions, sess.Deletions,
		createdMs, updatedMs, lastCompletedMs)
	if err != nil {
		return fmt.Errorf("store: create session %q: %w", sess.ID, err)
	}
	// If this is a child/subagent session, also record its harness on the parent session's used_harnesses_json.
	if parentSessionID != "" {
		childHarness := sess.LastTurnHarness
		if childHarness == "" {
			childHarness = sess.Harness
		}
		if canonicalHarnessKind(childHarness) != "" {
			var parentUsedRaw string
			if qErr := s.writeDB.QueryRowContext(ctx, `SELECT used_harnesses_json FROM sessions WHERE id = ?`, parentSessionID).Scan(&parentUsedRaw); qErr == nil {
				mergedParentUsed := marshalUsedHarnesses(mergeUsedHarnesses(unmarshalUsedHarnesses(parentUsedRaw), childHarness))
				if mergedParentUsed != "" && mergedParentUsed != parentUsedRaw {
					_, _ = s.writeDB.ExecContext(ctx, `UPDATE sessions SET used_harnesses_json = ? WHERE id = ?`, mergedParentUsed, parentSessionID)
				}
			}
		}
	}
	return nil
}

// UpdateSession updates mutable session configuration and metadata columns.
func (s *Store) UpdateSession(ctx context.Context, sess protocol.Session) error {
	capsBytes, err := json.Marshal(sess.Capabilities)
	if err != nil {
		return fmt.Errorf("store: marshal session capabilities: %w", err)
	}
	sourceCtxJSON, err := marshalSourceContext(sess.SourceContext)
	if err != nil {
		return fmt.Errorf("store: marshal session source_context: %w", err)
	}
	updatedMs := time.Now().UTC().UnixMilli()
	if !sess.UpdatedAt.IsZero() {
		updatedMs = sess.UpdatedAt.UTC().UnixMilli()
	}
	var lastCompletedMs int64
	if sess.LastCompletedAt != nil && !sess.LastCompletedAt.IsZero() {
		lastCompletedMs = sess.LastCompletedAt.UTC().UnixMilli()
	}
	parentSessionID := strings.TrimSpace(sess.ParentSessionID)
	roleName := protocol.NormalizeRoleName(sess.Role)
	ephemeralInt := boolToInt(sess.Ephemeral)
	lastTurnHarness := strings.TrimSpace(string(sess.LastTurnHarness))
	var existingUsedRaw string
	_ = s.writeDB.QueryRowContext(ctx, `SELECT used_harnesses_json FROM sessions WHERE id = ?`, sess.ID).Scan(&existingUsedRaw)
	mergedUsed := mergeUsedHarnesses(unmarshalUsedHarnesses(existingUsedRaw), sess.UsedHarnesses...)
	if lastTurnHarness != "" {
		mergedUsed = mergeUsedHarnesses(mergedUsed, protocol.HarnessKind(lastTurnHarness))
	}
	usedHarnessesJSON := marshalUsedHarnesses(mergedUsed)
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE sessions SET
			worktree_id         = ?,
			parent_session_id   = CASE WHEN ? != '' THEN ? ELSE parent_session_id END,
			role                = CASE WHEN ? != '' THEN ? ELSE role END,
			ephemeral           = CASE WHEN ? = 1 THEN 1 ELSE ephemeral END,
			title               = ?,
			harness             = ?,
			last_turn_harness   = CASE WHEN ? != '' THEN ? ELSE last_turn_harness END,
			used_harnesses_json = CASE WHEN ? != '' THEN ? ELSE used_harnesses_json END,
			model               = ?,
			reasoning_effort    = ?,
			access_mode         = ?,
			status              = ?,
			capabilities_json   = ?,
			source_context_json = ?,
			unread_approvals    = ?,
			unread              = ?,
			muted               = ?,
			pinned              = ?,
			additions           = ?,
			deletions           = ?,
			active_tool         = CASE WHEN ? IN ('idle', 'stopped', 'error') THEN '' ELSE active_tool END,
			pending_approval_json = CASE WHEN ? = 0 THEN '' ELSE pending_approval_json END,
			updated_at_ms       = ?,
			last_completed_at_ms = CASE WHEN ? > 0 THEN ? ELSE last_completed_at_ms END
		WHERE id = ?
	`, sess.WorktreeID, parentSessionID, parentSessionID, roleName, roleName, ephemeralInt,
		sess.Title, string(sess.Harness), lastTurnHarness, lastTurnHarness, usedHarnessesJSON, usedHarnessesJSON, sess.Model, sess.ReasoningEffort,
		string(sess.AccessMode), string(sess.Status), string(capsBytes),
		sourceCtxJSON,
		sess.UnreadApprovals, boolToInt(sess.Unread), boolToInt(sess.Muted), boolToInt(sess.Pinned), sess.Additions, sess.Deletions,
		string(sess.Status), sess.UnreadApprovals, updatedMs, lastCompletedMs, lastCompletedMs, sess.ID)
	if err != nil {
		return fmt.Errorf("store: update session %q: %w", sess.ID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", map[string]any{"session_id": sess.ID})
	}
	return nil
}

// ArchiveSession marks a session archived or unarchived. Archiving clears pinned
// so archived threads never unexpectedly stay pinned if later reactivated.
func (s *Store) ArchiveSession(ctx context.Context, sessionID string, archived bool) error {
	archivedInt := boolToInt(archived)
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE sessions
		SET archived = ?,
		    pinned = CASE WHEN ? = 1 THEN 0 ELSE pinned END,
		    updated_at_ms = ?
		WHERE id = ?
	`, archivedInt, archivedInt, time.Now().UTC().UnixMilli(), sessionID)
	if err != nil {
		return fmt.Errorf("store: archive session %q: %w", sessionID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", map[string]any{"session_id": sessionID})
	}
	return nil
}

// UnarchiveSessionIfArchived atomically unarchives sessionID when it is currently archived.
// It returns true iff the session transitioned from archived=1 to archived=0.
func (s *Store) UnarchiveSessionIfArchived(ctx context.Context, sessionID string) (bool, error) {
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE sessions
		SET archived = 0,
		    updated_at_ms = ?
		WHERE id = ? AND archived = 1
	`, time.Now().UTC().UnixMilli(), sessionID)
	if err != nil {
		return false, fmt.Errorf("store: unarchive session %q: %w", sessionID, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UpdateSessionPrefs updates per-session unread, muted, and/or pinned preference flags
// without bumping updated_at_ms (so toggling unread/mute/pin never alters chronological timestamps).
func (s *Store) UpdateSessionPrefs(ctx context.Context, sessionID string, unread *bool, muted *bool, pinned *bool) (protocol.Session, error) {
	sess, err := s.GetSession(ctx, sessionID)
	if err != nil {
		return protocol.Session{}, err
	}
	if unread != nil {
		sess.Unread = *unread
	}
	if muted != nil {
		sess.Muted = *muted
	}
	if pinned != nil {
		sess.Pinned = *pinned && !sess.Archived
	}
	res, err := s.writeDB.ExecContext(ctx, `
		UPDATE sessions SET unread = ?, muted = ?, pinned = ? WHERE id = ?
	`, boolToInt(sess.Unread), boolToInt(sess.Muted), boolToInt(sess.Pinned), sessionID)
	if err != nil {
		return protocol.Session{}, fmt.Errorf("store: update session prefs %q: %w", sessionID, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return protocol.Session{}, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", map[string]any{"session_id": sessionID})
	}
	return sess, nil
}

// DeleteSession removes an unconfirmed or rolled-back session row along with its
// session-scoped memories and cascaded session_events inside a single write transaction.
func (s *Store) DeleteSession(ctx context.Context, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id is required", nil)
	}
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin delete session tx %q: %w", sessionID, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "DELETE FROM session_memories WHERE session_id = ?", sessionID); err != nil {
		return fmt.Errorf("store: delete session memories %q: %w", sessionID, err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM peer_claims WHERE session_id = ?", sessionID); err != nil {
		return fmt.Errorf("store: delete peer claims %q: %w", sessionID, err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE id = ?", sessionID); err != nil {
		return fmt.Errorf("store: delete session %q: %w", sessionID, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit delete session %q: %w", sessionID, err)
	}
	return nil
}

// GetSession retrieves a full Session entity by ID.
func (s *Store) GetSession(ctx context.Context, sessionID string) (protocol.Session, error) {
	var sess protocol.Session
	var harness, lastTurnHarness, usedHarnessesJSON, accessMode, status, capsJSON, sourceCtxJSON string
	var ephemeralInt, unreadInt, mutedInt, pinnedInt, archivedInt int
	var createdMs, updatedMs, lastCompletedMs int64

	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, project_id, worktree_id, host_id, parent_session_id,
		       role, ephemeral,
		       title, harness, last_turn_harness, used_harnesses_json, model, reasoning_effort, access_mode, status, capabilities_json,
		       source_context_json,
		       last_seq, unread_approvals, unread, muted, pinned, archived, additions, deletions,
		       created_at_ms, updated_at_ms, last_completed_at_ms
		FROM sessions WHERE id = ?
	`, sessionID).Scan(
		&sess.ID, &sess.ProjectID, &sess.WorktreeID, &sess.HostID, &sess.ParentSessionID,
		&sess.Role, &ephemeralInt,
		&sess.Title, &harness, &lastTurnHarness, &usedHarnessesJSON, &sess.Model, &sess.ReasoningEffort, &accessMode, &status, &capsJSON,
		&sourceCtxJSON,
		&sess.LastSeq, &sess.UnreadApprovals, &unreadInt, &mutedInt, &pinnedInt, &archivedInt, &sess.Additions, &sess.Deletions,
		&createdMs, &updatedMs, &lastCompletedMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return sess, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", map[string]any{"session_id": sessionID})
	}
	if err != nil {
		return sess, fmt.Errorf("store: get session %q: %w", sessionID, err)
	}

	sess.Harness = protocol.HarnessKind(harness)
	sess.LastTurnHarness = protocol.HarnessKind(strings.TrimSpace(lastTurnHarness))
	sess.UsedHarnesses = unmarshalUsedHarnesses(usedHarnessesJSON)
	sess.Ephemeral = ephemeralInt != 0
	sess.AccessMode = protocol.AccessMode(accessMode)
	sess.Status = protocol.SessionStatus(status)
	sess.Unread = unreadInt != 0
	sess.Muted = mutedInt != 0
	sess.Pinned = pinnedInt != 0
	sess.Archived = archivedInt != 0
	if capsJSON != "" {
		_ = json.Unmarshal([]byte(capsJSON), &sess.Capabilities)
	}
	sess.SourceContext = unmarshalSourceContext(sourceCtxJSON)
	sess.CreatedAt = time.UnixMilli(createdMs).UTC()
	sess.UpdatedAt = time.UnixMilli(updatedMs).UTC()
	if lastCompletedMs > 0 {
		t := time.UnixMilli(lastCompletedMs).UTC()
		sess.LastCompletedAt = &t
	}
	return sess, nil
}

// ListSessions lists sessions for projectID (or all projects if projectID == "").
func (s *Store) ListSessions(ctx context.Context, projectID string, includeArchived bool) ([]protocol.Session, error) {
	var query strings.Builder
	var args []any
	query.WriteString(`
		SELECT id, project_id, worktree_id, host_id, parent_session_id,
		       role, ephemeral,
		       title, harness, last_turn_harness, used_harnesses_json, model, reasoning_effort, access_mode, status, capabilities_json,
		       source_context_json,
		       last_seq, unread_approvals, unread, muted, pinned, archived, additions, deletions,
		       created_at_ms, updated_at_ms, last_completed_at_ms
		FROM sessions
		WHERE 1 = 1
	`)
	if projectID != "" {
		query.WriteString(" AND project_id = ?")
		args = append(args, projectID)
	}
	if !includeArchived {
		query.WriteString(" AND archived = 0")
	}
	query.WriteString(" ORDER BY pinned DESC, updated_at_ms DESC, id ASC")

	rows, err := s.readDB.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("store: list sessions: %w", err)
	}
	defer rows.Close()

	out := []protocol.Session{}
	for rows.Next() {
		var sess protocol.Session
		var harness, lastTurnHarness, usedHarnessesJSON, accessMode, status, capsJSON, sourceCtxJSON string
		var ephemeralInt, unreadInt, mutedInt, pinnedInt, archivedInt int
		var createdMs, updatedMs, lastCompletedMs int64
		if err := rows.Scan(
			&sess.ID, &sess.ProjectID, &sess.WorktreeID, &sess.HostID, &sess.ParentSessionID,
			&sess.Role, &ephemeralInt,
			&sess.Title, &harness, &lastTurnHarness, &usedHarnessesJSON, &sess.Model, &sess.ReasoningEffort, &accessMode, &status, &capsJSON,
			&sourceCtxJSON,
			&sess.LastSeq, &sess.UnreadApprovals, &unreadInt, &mutedInt, &pinnedInt, &archivedInt, &sess.Additions, &sess.Deletions,
			&createdMs, &updatedMs, &lastCompletedMs,
		); err != nil {
			return nil, fmt.Errorf("store: scan session: %w", err)
		}
		sess.Harness = protocol.HarnessKind(harness)
		sess.LastTurnHarness = protocol.HarnessKind(strings.TrimSpace(lastTurnHarness))
		sess.UsedHarnesses = unmarshalUsedHarnesses(usedHarnessesJSON)
		sess.Ephemeral = ephemeralInt != 0
		sess.AccessMode = protocol.AccessMode(accessMode)
		sess.Status = protocol.SessionStatus(status)
		sess.Unread = unreadInt != 0
		sess.Muted = mutedInt != 0
		sess.Pinned = pinnedInt != 0
		sess.Archived = archivedInt != 0
		if capsJSON != "" {
			_ = json.Unmarshal([]byte(capsJSON), &sess.Capabilities)
		}
		sess.SourceContext = unmarshalSourceContext(sourceCtxJSON)
		sess.CreatedAt = time.UnixMilli(createdMs).UTC()
		sess.UpdatedAt = time.UnixMilli(updatedMs).UTC()
		if lastCompletedMs > 0 {
			t := time.UnixMilli(lastCompletedMs).UTC()
			sess.LastCompletedAt = &t
		}
		out = append(out, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate sessions: %w", err)
	}
	return out, nil
}

// GetSessionDigest returns a compact state projection without replaying the event log.
func (s *Store) GetSessionDigest(ctx context.Context, sessionID string) (protocol.SessionDigest, error) {
	var d protocol.SessionDigest
	var status, lastTurnHarness, usedHarnessesJSON, pendingApprovalJSON string
	var ephemeralInt int
	var updatedMs, lastCompletedMs int64

	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, last_seq, status, title, role, ephemeral, last_turn_harness, used_harnesses_json, summary, active_tool,
		       pending_approval_json, additions, deletions, updated_at_ms, last_completed_at_ms
		FROM sessions WHERE id = ?
	`, sessionID).Scan(
		&d.SessionID, &d.LastSeq, &status, &d.Title, &d.Role, &ephemeralInt, &lastTurnHarness, &usedHarnessesJSON, &d.Summary, &d.ActiveTool,
		&pendingApprovalJSON, &d.Additions, &d.Deletions, &updatedMs, &lastCompletedMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return d, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", map[string]any{"session_id": sessionID})
	}
	if err != nil {
		return d, fmt.Errorf("store: get session digest %q: %w", sessionID, err)
	}

	d.Status = protocol.SessionStatus(status)
	d.Ephemeral = ephemeralInt != 0
	d.LastTurnHarness = protocol.HarnessKind(strings.TrimSpace(lastTurnHarness))
	d.UsedHarnesses = unmarshalUsedHarnesses(usedHarnessesJSON)
	d.UpdatedAt = time.UnixMilli(updatedMs).UTC()
	if lastCompletedMs > 0 {
		t := time.UnixMilli(lastCompletedMs).UTC()
		d.LastCompletedAt = &t
	}
	if strings.TrimSpace(pendingApprovalJSON) != "" {
		var req protocol.ApprovalRequest
		if err := json.Unmarshal([]byte(pendingApprovalJSON), &req); err == nil {
			d.PendingApproval = &req
		}
	}
	return d, nil
}

// RecoverInterruptedSessionsOnStartup heals sessions left in non-resumable transient states
// after a prior daemon crash or force-kill (since no harness subprocess survives across restarts):
//   - sessions stuck in `running` or `waiting_approval`
//   - sessions stuck in `error` whose latest `session.error` event has an empty `turn_id` and
//     `Error.ErrorCode == protocol.ErrHarnessUnavailable` (spurious idle subprocess disconnect)
//
// Each matched session is transitioned to `stopped` via AppendEventPreservingUpdatedAt so both
// the `sessions` projection columns (`status`, `active_tool`, `unread_approvals`,
// `pending_approval_json`) and the canonical event log converge without bumping `updated_at_ms`.
func (s *Store) RecoverInterruptedSessionsOnStartup(ctx context.Context) (int, error) {
	if s == nil {
		return 0, nil
	}

	type candidate struct {
		id     string
		status protocol.SessionStatus
	}
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, status
		FROM sessions
		WHERE status IN (?, ?, ?)
		ORDER BY id ASC
	`, string(protocol.SessionRunning), string(protocol.SessionWaitingApproval), string(protocol.SessionError))
	if err != nil {
		return 0, fmt.Errorf("store: list interrupted sessions for startup recovery: %w", err)
	}

	var candidates []candidate
	for rows.Next() {
		var id, st string
		if scanErr := rows.Scan(&id, &st); scanErr != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("store: scan interrupted session candidate: %w", scanErr)
		}
		candidates = append(candidates, candidate{id: id, status: protocol.SessionStatus(st)})
	}
	if iterErr := rows.Err(); iterErr != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("store: iterate interrupted session candidates: %w", iterErr)
	}
	_ = rows.Close()

	var toRecover []string
	for _, c := range candidates {
		switch c.status {
		case protocol.SessionRunning, protocol.SessionWaitingApproval:
			toRecover = append(toRecover, c.id)
		case protocol.SessionError:
			var turnID, payloadJSON string
			qErr := s.readDB.QueryRowContext(ctx, `
				SELECT turn_id, payload_json
				FROM session_events
				WHERE session_id = ? AND event_type = ?
				ORDER BY seq DESC
				LIMIT 1
			`, c.id, string(protocol.EventSessionError)).Scan(&turnID, &payloadJSON)
			if errors.Is(qErr, sql.ErrNoRows) {
				continue
			}
			if qErr != nil {
				return 0, fmt.Errorf("store: query latest session.error for %q: %w", c.id, qErr)
			}
			if strings.TrimSpace(turnID) != "" {
				continue
			}
			var errPayload protocol.SessionErrorPayload
			if json.Unmarshal([]byte(payloadJSON), &errPayload) != nil {
				continue
			}
			if errPayload.Error.ErrorCode == protocol.ErrHarnessUnavailable {
				toRecover = append(toRecover, c.id)
			}
		}
	}

	recovered := 0
	for _, id := range toRecover {
		sess, err := s.GetSession(ctx, id)
		if err != nil {
			return recovered, fmt.Errorf("store: load session %q for startup recovery: %w", id, err)
		}
		sess.Status = protocol.SessionStopped
		sess.UnreadApprovals = 0
		if _, err := s.AppendEventPreservingUpdatedAt(ctx, sess.ID, "", protocol.EventSessionUpdated, sess); err != nil {
			return recovered, fmt.Errorf("store: recover interrupted session %q: %w", sess.ID, err)
		}
		recovered++
	}
	return recovered, nil
}

// AppendEvent atomically allocates monotonic global `seq` + `session_seq`, persists
// the canonical event (preserving any `client_msg_id` field verbatim in `payload_json`),
// and updates the projected digest columns on `sessions` inside a single write transaction.
//
// `sessions.updated_at_ms` is advanced only for lifecycle milestone events
// (`protocol.EventAdvancesSessionActivity(typ)`), preserving the previous timestamp
// for high-frequency streaming/progress/diff events so "Last updated" sorting stays stable.
func (s *Store) AppendEvent(ctx context.Context, sessionID, turnID string, typ protocol.EventType, payload any) (protocol.EventEnvelope, error) {
	return s.appendEvent(ctx, sessionID, turnID, typ, payload, !protocol.EventAdvancesSessionActivity(typ))
}

// AppendEventPreservingUpdatedAt behaves like AppendEvent, except it keeps the session's
// existing `updated_at_ms` untouched so non-activity preference updates (such as toggling
// unread/muted flags) sync across clients without altering Updated-order sorting.
func (s *Store) AppendEventPreservingUpdatedAt(ctx context.Context, sessionID, turnID string, typ protocol.EventType, payload any) (protocol.EventEnvelope, error) {
	return s.appendEvent(ctx, sessionID, turnID, typ, payload, true)
}

func (s *Store) appendEvent(ctx context.Context, sessionID, turnID string, typ protocol.EventType, payload any, preserveUpdatedAt bool) (protocol.EventEnvelope, error) {
	var env protocol.EventEnvelope
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(string(typ)) == "" {
		return env, protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "session_id and event type are required", nil)
	}

	payloadJSON, err := encodePayloadPreservingFields(payload)
	if err != nil {
		return env, fmt.Errorf("store: marshal event payload (%s): %w", typ, err)
	}

	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return env, fmt.Errorf("store: begin append event tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		curSessionSeq       uint64
		curHarness          string
		lastTurnHarness     string
		usedHarnessesJSON   string
		status              string
		unreadApprovals     int
		unread              int
		additions           int
		deletions           int
		summary             string
		activeTool          string
		pendingApprovalJSON string
		curUpdatedMs        int64
		lastCompletedMs     int64
	)

	err = tx.QueryRowContext(ctx, `
		SELECT session_seq, harness, last_turn_harness, used_harnesses_json, status, unread_approvals, unread, additions, deletions,
		       summary, active_tool, pending_approval_json, updated_at_ms, last_completed_at_ms
		FROM sessions WHERE id = ?
	`, sessionID).Scan(
		&curSessionSeq, &curHarness, &lastTurnHarness, &usedHarnessesJSON, &status, &unreadApprovals, &unread, &additions, &deletions,
		&summary, &activeTool, &pendingApprovalJSON, &curUpdatedMs, &lastCompletedMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return env, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", map[string]any{"session_id": sessionID})
	}
	if err != nil {
		return env, fmt.Errorf("store: load session state for append %q: %w", sessionID, err)
	}

	nextSessionSeq := curSessionSeq + 1
	nowMs := time.Now().UTC().UnixMilli()
	updatedMs := nowMs
	if preserveUpdatedAt && curUpdatedMs > 0 {
		updatedMs = curUpdatedMs
	}

	res, err := tx.ExecContext(ctx, `
		INSERT INTO session_events (session_id, session_seq, turn_id, event_type, payload_json, created_at_ms)
		VALUES (?, ?, ?, ?, ?, ?)
	`, sessionID, nextSessionSeq, turnID, string(typ), string(payloadJSON), nowMs)
	if err != nil {
		return env, fmt.Errorf("store: insert session_event (%s): %w", typ, err)
	}
	seqID, err := res.LastInsertId()
	if err != nil {
		return env, fmt.Errorf("store: retrieve inserted seq: %w", err)
	}
	seq := uint64(seqID)

	if isSupersededSnapshotEvent(typ) {
		if _, err := tx.ExecContext(ctx, `
			DELETE FROM session_events
			WHERE session_id = ? AND event_type = ? AND seq < ?
		`, sessionID, string(typ), seq); err != nil {
			return env, fmt.Errorf("store: compact superseded %s events: %w", typ, err)
		}
	}

	switch typ {
	case protocol.EventMessageCompleted:
		if turnID != "" {
			if err := compactTurnEventsTx(ctx, tx, sessionID, turnID, true); err != nil {
				return env, err
			}
		}
	case protocol.EventTurnCompleted:
		if turnID != "" {
			if err := compactTurnEventsTx(ctx, tx, sessionID, turnID, false); err != nil {
				return env, err
			}
		}
	case protocol.EventSessionError:
		var errPayload protocol.SessionErrorPayload
		if turnID != "" && json.Unmarshal(payloadJSON, &errPayload) == nil && !errPayload.Recoverable {
			if err := compactTurnEventsTx(ctx, tx, sessionID, turnID, false); err != nil {
				return env, err
			}
		}
	case protocol.EventSessionUpdated:
		var updated protocol.Session
		if turnID != "" && json.Unmarshal(payloadJSON, &updated) == nil && updated.Status == protocol.SessionStopped {
			if err := compactTurnEventsTx(ctx, tx, sessionID, turnID, false); err != nil {
				return env, err
			}
		}
	}

	usedHarnesses := unmarshalUsedHarnesses(usedHarnessesJSON)

	// Apply event projection onto session digest columns without mutating payloadJSON.
	switch typ {
	case protocol.EventSessionUpdated:
		var updated protocol.Session
		if json.Unmarshal(payloadJSON, &updated) == nil && updated.Status == protocol.SessionStopped {
			status = string(protocol.SessionStopped)
			activeTool = ""
			unreadApprovals = 0
			pendingApprovalJSON = ""
		}

	case protocol.EventTurnStarted:
		status = string(protocol.SessionRunning)
		unread = 0
		var ts protocol.TurnStartedPayload
		if json.Unmarshal(payloadJSON, &ts) == nil && strings.TrimSpace(string(ts.Harness)) != "" {
			lastTurnHarness = strings.TrimSpace(string(ts.Harness))
		} else if strings.TrimSpace(curHarness) != "" {
			lastTurnHarness = strings.TrimSpace(curHarness)
		}
		if lastTurnHarness != "" {
			usedHarnesses = mergeUsedHarnesses(usedHarnesses, protocol.HarnessKind(lastTurnHarness))
		}

	case protocol.EventTurnCompleted:
		status = string(protocol.SessionIdle)
		activeTool = ""
		unreadApprovals = 0
		pendingApprovalJSON = ""
		var tc protocol.TurnCompletedPayload
		if json.Unmarshal(payloadJSON, &tc) == nil {
			if strings.TrimSpace(string(tc.Harness)) != "" {
				lastTurnHarness = strings.TrimSpace(string(tc.Harness))
			} else if strings.TrimSpace(curHarness) != "" {
				lastTurnHarness = strings.TrimSpace(curHarness)
			}
			sr := strings.ToLower(strings.TrimSpace(tc.StopReason))
			if sr == "error" {
				status = string(protocol.SessionError)
			} else {
				lastCompletedMs = nowMs
				if sr != "cancelled" {
					unread = 1
				}
			}
		} else {
			if strings.TrimSpace(curHarness) != "" {
				lastTurnHarness = strings.TrimSpace(curHarness)
			}
			lastCompletedMs = nowMs
			unread = 1
		}
		if lastTurnHarness != "" {
			usedHarnesses = mergeUsedHarnesses(usedHarnesses, protocol.HarnessKind(lastTurnHarness))
		}

	case protocol.EventWorkLogEntry:
		var wl protocol.WorkLogPayload
		if json.Unmarshal(payloadJSON, &wl) == nil && wl.Subagent != nil && strings.TrimSpace(string(wl.Subagent.Harness)) != "" {
			usedHarnesses = mergeUsedHarnesses(usedHarnesses, wl.Subagent.Harness)
		}

	case protocol.EventToolCallStarted:
		var tc protocol.ToolCallPayload
		if json.Unmarshal(payloadJSON, &tc) == nil && tc.Name != "" {
			activeTool = tc.Name
		}

	case protocol.EventToolCallUpdated:
		var tc protocol.ToolCallUpdatePayload
		if json.Unmarshal(payloadJSON, &tc) == nil && (tc.Status == "done" || tc.Status == "failed") {
			activeTool = ""
		}

	case protocol.EventDiffUpdated:
		var diff protocol.DiffUpdatedPayload
		if json.Unmarshal(payloadJSON, &diff) == nil {
			additions = diff.TotalAdditions
			deletions = diff.TotalDeletions
		}

	case protocol.EventApprovalRequested:
		status = string(protocol.SessionWaitingApproval)
		unreadApprovals++
		pendingApprovalJSON = string(payloadJSON)

	case protocol.EventApprovalResolved:
		if unreadApprovals > 0 {
			unreadApprovals--
		}
		pendingApprovalJSON = ""
		var resolved protocol.ApprovalResolution
		_ = json.Unmarshal(payloadJSON, &resolved)
		isCancelledFallback := resolved.Decision == protocol.DecisionDeny &&
			(resolved.Note == "cancelled" || resolved.Note == "context_cancelled" || resolved.Note == "context canceled" || resolved.Note == "daemon_shutdown")
		if status == string(protocol.SessionWaitingApproval) && !isCancelledFallback && unreadApprovals == 0 {
			status = string(protocol.SessionRunning)
		}

	case protocol.EventMessageCompleted:
		var msg protocol.MessageCompletedPayload
		if json.Unmarshal(payloadJSON, &msg) == nil {
			if preview := truncateSummary(msg.Content, maxSummaryRunes); preview != "" {
				summary = preview
			}
		}

	case protocol.EventSessionError:
		status = string(protocol.SessionError)
		activeTool = ""
		unreadApprovals = 0
		pendingApprovalJSON = ""
	}

	usedHarnessesJSON = marshalUsedHarnesses(usedHarnesses)

	if _, err := tx.ExecContext(ctx, `
		UPDATE sessions SET
			status                = ?,
			last_turn_harness     = ?,
			used_harnesses_json   = ?,
			last_seq              = ?,
			session_seq           = ?,
			unread_approvals      = ?,
			unread                = ?,
			additions             = ?,
			deletions             = ?,
			summary               = ?,
			active_tool           = ?,
			pending_approval_json = ?,
			updated_at_ms         = ?,
			last_completed_at_ms  = ?
		WHERE id = ?
	`, status, lastTurnHarness, usedHarnessesJSON, seq, nextSessionSeq, unreadApprovals, unread, additions, deletions,
		summary, activeTool, pendingApprovalJSON, updatedMs, lastCompletedMs, sessionID); err != nil {
		return env, fmt.Errorf("store: update session digest %q: %w", sessionID, err)
	}

	if err := tx.Commit(); err != nil {
		return env, fmt.Errorf("store: commit append event: %w", err)
	}

	s.advanceCurrentSeq(seq)

	return protocol.EventEnvelope{
		Seq:        seq,
		SessionSeq: nextSessionSeq,
		SessionID:  sessionID,
		TurnID:     turnID,
		Timestamp:  time.UnixMilli(nowMs).UTC(),
		Type:       typ,
		Payload:    json.RawMessage(payloadJSON),
	}, nil
}

func encodePayloadPreservingFields(payload any) ([]byte, error) {
	if payload == nil {
		return []byte("{}"), nil
	}
	switch v := payload.(type) {
	case json.RawMessage:
		trimmed := bytes.TrimSpace(v)
		if len(trimmed) == 0 {
			return []byte("{}"), nil
		}
		if !json.Valid(trimmed) {
			return nil, errors.New("invalid json.RawMessage payload")
		}
		copied := make([]byte, len(trimmed))
		copy(copied, trimmed)
		return copied, nil
	case []byte:
		trimmed := bytes.TrimSpace(v)
		if len(trimmed) == 0 {
			return []byte("{}"), nil
		}
		if !json.Valid(trimmed) {
			return nil, errors.New("invalid []byte JSON payload")
		}
		copied := make([]byte, len(trimmed))
		copy(copied, trimmed)
		return copied, nil
	default:
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		if len(b) == 0 || bytes.Equal(b, []byte("null")) {
			return []byte("{}"), nil
		}
		return b, nil
	}
}

func truncateSummary(text string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(text), " ")
	if collapsed == "" {
		return ""
	}
	runes := []rune(collapsed)
	if len(runes) <= maxRunes {
		return collapsed
	}
	return string(runes[:maxRunes-1]) + "…"
}

// ReplayEvents returns canonical events with seq > params.AfterSeq in ascending order.
func (s *Store) ReplayEvents(ctx context.Context, params protocol.ReplayEventsParams) (protocol.ReplayEventsResult, error) {
	limit := params.Limit
	if limit <= 0 {
		limit = defaultReplayLimit
	}
	maxBytes := int(s.replayMaxBytes.Load())
	if maxBytes <= 0 {
		maxBytes = defaultReplayMaxBytes
	}

	tx, err := s.readDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return protocol.ReplayEventsResult{}, fmt.Errorf("store: begin replay events tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Pin a single SQLite WAL read snapshot across both the global sequence watermark
	// queries and the session_events scan so CurrentSeq never leaps ahead of the rows
	// visible in this snapshot under concurrent writeDB commits.
	var snapshotSeq uint64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(seq), 0) FROM session_events").Scan(&snapshotSeq); err != nil {
		return protocol.ReplayEventsResult{}, fmt.Errorf("store: query replay snapshot max(seq): %w", err)
	}
	var seqTableVal uint64
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(seq, 0) FROM sqlite_sequence WHERE name = 'session_events'").Scan(&seqTableVal); err == nil && seqTableVal > snapshotSeq {
		snapshotSeq = seqTableVal
	}

	var rows *sql.Rows
	if params.SessionID != "" {
		if params.ExcludeDiffs {
			rows, err = tx.QueryContext(ctx, `
				SELECT seq, session_seq, session_id, turn_id, event_type, payload_json, created_at_ms
				FROM session_events
				WHERE session_id = ? AND seq > ? AND event_type != ?
				ORDER BY seq ASC
				LIMIT ?
			`, params.SessionID, params.AfterSeq, string(protocol.EventDiffUpdated), limit+1)
		} else {
			rows, err = tx.QueryContext(ctx, `
				SELECT seq, session_seq, session_id, turn_id, event_type, payload_json, created_at_ms
				FROM session_events
				WHERE session_id = ? AND seq > ?
				ORDER BY seq ASC
				LIMIT ?
			`, params.SessionID, params.AfterSeq, limit+1)
		}
	} else if params.ExcludeDiffs {
		// Host-level replay skips heavy historical events belonging to already-archived
		// sessions across ALL replay pages, while preserving session.updated/session.deleted
		// lifecycle notices during incremental catch-up (AfterSeq > 0) so already-connected
		// clients evict newly archived threads. When ExcludeDiffs is true, diff.updated
		// events are also excluded in SQL to keep initial/remote replay payloads compact.
		rows, err = tx.QueryContext(ctx, `
			SELECT e.seq, e.session_seq, e.session_id, e.turn_id, e.event_type, e.payload_json, e.created_at_ms
			FROM session_events e
			LEFT JOIN sessions s ON s.id = e.session_id
			WHERE e.seq > ?
			  AND e.event_type != ?
			  AND (
			    s.archived IS NULL
			    OR s.archived = 0
			    OR (? > 0 AND e.event_type IN ('session.updated', 'session.deleted'))
			  )
			ORDER BY e.seq ASC
			LIMIT ?
		`, params.AfterSeq, string(protocol.EventDiffUpdated), params.AfterSeq, limit+1)
	} else {
		// Host-level replay skips heavy historical events belonging to already-archived
		// sessions across ALL replay pages, while preserving session.updated/session.deleted
		// lifecycle notices during incremental catch-up (AfterSeq > 0) so already-connected
		// clients evict newly archived threads. Archived session timelines remain fully
		// replayable on demand via explicit SessionID != "".
		rows, err = tx.QueryContext(ctx, `
			SELECT e.seq, e.session_seq, e.session_id, e.turn_id, e.event_type, e.payload_json, e.created_at_ms
			FROM session_events e
			LEFT JOIN sessions s ON s.id = e.session_id
			WHERE e.seq > ?
			  AND (
			    s.archived IS NULL
			    OR s.archived = 0
			    OR (? > 0 AND e.event_type IN ('session.updated', 'session.deleted'))
			  )
			ORDER BY e.seq ASC
			LIMIT ?
		`, params.AfterSeq, params.AfterSeq, limit+1)
	}
	if err != nil {
		return protocol.ReplayEventsResult{}, fmt.Errorf("store: replay events: %w", err)
	}
	defer rows.Close()

	events := make([]protocol.EventEnvelope, 0, min(limit+1, 64))
	accumulatedBytes := 0
	hasMore := false
	for rows.Next() {
		if len(events) >= limit {
			hasMore = true
			break
		}
		var (
			env       protocol.EventEnvelope
			typ       string
			payload   string
			createdMs int64
		)
		if err := rows.Scan(&env.Seq, &env.SessionSeq, &env.SessionID, &env.TurnID, &typ, &payload, &createdMs); err != nil {
			return protocol.ReplayEventsResult{}, fmt.Errorf("store: scan replay event: %w", err)
		}
		eventBytes := len(payload) + replayEnvelopeOverheadBytes
		if len(events) > 0 && accumulatedBytes+eventBytes > maxBytes {
			hasMore = true
			break
		}
		env.Type = protocol.EventType(typ)
		env.Timestamp = time.UnixMilli(createdMs).UTC()
		env.Payload = json.RawMessage(payload)
		events = append(events, env)
		accumulatedBytes += eventBytes
	}
	if err := rows.Err(); err != nil {
		return protocol.ReplayEventsResult{}, fmt.Errorf("store: iterate replay events: %w", err)
	}
	if err := rows.Close(); err != nil {
		return protocol.ReplayEventsResult{}, fmt.Errorf("store: close replay events rows: %w", err)
	}

	curSeq := snapshotSeq
	if len(events) > 0 && events[len(events)-1].Seq > curSeq {
		curSeq = events[len(events)-1].Seq
	}

	return protocol.ReplayEventsResult{
		Events:     events,
		CurrentSeq: curSeq,
		HasMore:    hasMore,
		Compacted:  true,
	}, nil
}

// UpsertMemory inserts or updates a backend-owned memory record keyed by (project_id, session_id, scope, mem_key).
func (s *Store) UpsertMemory(ctx context.Context, m MemoryEntry) error {
	if strings.TrimSpace(m.ProjectID) == "" || strings.TrimSpace(m.Scope) == "" || strings.TrimSpace(m.Key) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "memory project_id, scope, and key are required", nil)
	}
	switch m.Scope {
	case "project", "session", "preference", "template", "office":
	default:
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, fmt.Sprintf("invalid memory scope %q", m.Scope), nil)
	}

	id := strings.TrimSpace(m.ID)
	if id == "" {
		var err error
		id, err = randomHexID("mem_")
		if err != nil {
			return err
		}
	}
	tags := m.Tags
	if tags == nil {
		tags = []string{}
	}
	tagsBytes, err := json.Marshal(tags)
	if err != nil {
		return fmt.Errorf("store: marshal memory tags: %w", err)
	}
	updatedMs := time.Now().UTC().UnixMilli()
	if !m.UpdatedAt.IsZero() {
		updatedMs = m.UpdatedAt.UTC().UnixMilli()
	}

	_, err = s.writeDB.ExecContext(ctx, `
		INSERT INTO session_memories (id, project_id, session_id, scope, mem_key, content, tags_json, updated_at_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(project_id, session_id, scope, mem_key) DO UPDATE SET
			content       = excluded.content,
			tags_json     = excluded.tags_json,
			updated_at_ms = excluded.updated_at_ms
	`, id, m.ProjectID, m.SessionID, m.Scope, m.Key, m.Content, string(tagsBytes), updatedMs)
	if err != nil {
		return fmt.Errorf("store: upsert memory (%s/%s): %w", m.Scope, m.Key, err)
	}
	return nil
}

// ListMemories lists memories for projectID, optionally filtered by scope.
func (s *Store) ListMemories(ctx context.Context, projectID, scope string) ([]MemoryEntry, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if scope != "" {
		rows, err = s.readDB.QueryContext(ctx, `
			SELECT id, project_id, session_id, scope, mem_key, content, tags_json, updated_at_ms
			FROM session_memories
			WHERE project_id = ? AND scope = ?
			ORDER BY updated_at_ms DESC, mem_key ASC
		`, projectID, scope)
	} else {
		rows, err = s.readDB.QueryContext(ctx, `
			SELECT id, project_id, session_id, scope, mem_key, content, tags_json, updated_at_ms
			FROM session_memories
			WHERE project_id = ?
			ORDER BY updated_at_ms DESC, mem_key ASC
		`, projectID)
	}
	if err != nil {
		return nil, fmt.Errorf("store: list memories: %w", err)
	}
	defer rows.Close()

	out := []MemoryEntry{}
	for rows.Next() {
		var (
			m         MemoryEntry
			tagsJSON  string
			updatedMs int64
		)
		if err := rows.Scan(&m.ID, &m.ProjectID, &m.SessionID, &m.Scope, &m.Key, &m.Content, &tagsJSON, &updatedMs); err != nil {
			return nil, fmt.Errorf("store: scan memory: %w", err)
		}
		if tagsJSON != "" {
			_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
		}
		m.UpdatedAt = time.UnixMilli(updatedMs).UTC()
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate memories: %w", err)
	}
	return out, nil
}

// GetMemory fetches a single memory entry keyed by (project_id, session_id, scope, mem_key).
func (s *Store) GetMemory(ctx context.Context, projectID, sessionID, scope, key string) (MemoryEntry, bool, error) {
	var (
		m         MemoryEntry
		tagsJSON  string
		updatedMs int64
	)
	err := s.readDB.QueryRowContext(ctx, `
		SELECT id, project_id, session_id, scope, mem_key, content, tags_json, updated_at_ms
		FROM session_memories
		WHERE project_id = ? AND session_id = ? AND scope = ? AND mem_key = ?
	`, projectID, sessionID, scope, key).Scan(
		&m.ID, &m.ProjectID, &m.SessionID, &m.Scope, &m.Key, &m.Content, &tagsJSON, &updatedMs,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return MemoryEntry{}, false, nil
	}
	if err != nil {
		return MemoryEntry{}, false, fmt.Errorf("store: get memory (%s/%s): %w", scope, key, err)
	}
	if tagsJSON != "" {
		_ = json.Unmarshal([]byte(tagsJSON), &m.Tags)
	}
	m.UpdatedAt = time.UnixMilli(updatedMs).UTC()
	return m, true, nil
}

// DeleteMemory removes a single memory entry keyed by (project_id, session_id, scope, mem_key).
func (s *Store) DeleteMemory(ctx context.Context, projectID, sessionID, scope, key string) error {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(scope) == "" || strings.TrimSpace(key) == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "memory project_id, scope, and key are required", nil)
	}
	if _, err := s.writeDB.ExecContext(ctx, `
		DELETE FROM session_memories
		WHERE project_id = ? AND session_id = ? AND scope = ? AND mem_key = ?
	`, projectID, sessionID, scope, key); err != nil {
		return fmt.Errorf("store: delete memory (%s/%s): %w", scope, key, err)
	}
	return nil
}

// DeleteMemoryByKey removes memory rows matching (project_id, scope, mem_key) regardless of session_id.
func (s *Store) DeleteMemoryByKey(ctx context.Context, projectID, scope, key string) error {
	projectID = strings.TrimSpace(projectID)
	scope = strings.TrimSpace(scope)
	key = strings.TrimSpace(key)
	if projectID == "" || scope == "" || key == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "memory project_id, scope, and key are required", nil)
	}
	if _, err := s.writeDB.ExecContext(ctx, `
		DELETE FROM session_memories
		WHERE project_id = ? AND scope = ? AND mem_key = ?
	`, projectID, scope, key); err != nil {
		return fmt.Errorf("store: delete memory by key (%s/%s): %w", scope, key, err)
	}
	return nil
}

// RecordPairedToken stores the SHA-256 hex digest of an issued remote device token.
func (s *Store) RecordPairedToken(ctx context.Context, id, clientName, platform, tokenSHA256Hex string) error {
	normalizedHash := strings.ToLower(strings.TrimSpace(tokenSHA256Hex))
	if strings.TrimSpace(id) == "" || len(normalizedHash) != 64 {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "valid client id and 64-char sha256 hex digest required", nil)
	}
	nowMs := time.Now().UTC().UnixMilli()
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO paired_clients (id, client_name, client_platform, token_sha256_hex, issued_at_ms, last_seen_at_ms, revoked)
		VALUES (?, ?, ?, ?, ?, ?, 0)
	`, id, clientName, platform, normalizedHash, nowMs, nowMs)
	if err != nil {
		return fmt.Errorf("store: record paired token %q: %w", id, err)
	}
	return nil
}

// LookupPairedClientID hashes rawToken with SHA-256, compares against active
// non-revoked paired_clients in constant time, refreshes last_seen_at_ms on match,
// and returns the matched paired client ID (or "" when no active client matches).
func (s *Store) LookupPairedClientID(ctx context.Context, rawToken string) (string, error) {
	if strings.TrimSpace(rawToken) == "" {
		return "", nil
	}
	sum := sha256.Sum256([]byte(rawToken))
	candidateHex := hex.EncodeToString(sum[:])

	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, token_sha256_hex, revoked
		FROM paired_clients
	`)
	if err != nil {
		return "", fmt.Errorf("store: query paired tokens: %w", err)
	}

	var matchedID string
	for rows.Next() {
		var (
			id      string
			hashHex string
			revoked int
		)
		if scanErr := rows.Scan(&id, &hashHex, &revoked); scanErr != nil {
			_ = rows.Close()
			return "", fmt.Errorf("store: scan paired token: %w", scanErr)
		}
		eq := subtle.ConstantTimeCompare([]byte(strings.ToLower(hashHex)), []byte(candidateHex))
		if eq == 1 && revoked == 0 {
			matchedID = id
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return "", fmt.Errorf("store: iterate paired tokens: %w", err)
	}
	_ = rows.Close()

	if matchedID == "" {
		return "", nil
	}

	_, _ = s.writeDB.ExecContext(ctx, `
		UPDATE paired_clients SET last_seen_at_ms = ? WHERE id = ?
	`, time.Now().UTC().UnixMilli(), matchedID)
	return matchedID, nil
}

// VerifyPairedToken hashes rawToken with SHA-256, compares against active non-revoked
// paired_clients in constant time, and refreshes last_seen_at_ms on match.
func (s *Store) VerifyPairedToken(ctx context.Context, rawToken string) (bool, error) {
	matchedID, err := s.LookupPairedClientID(ctx, rawToken)
	if err != nil {
		return false, err
	}
	return matchedID != "", nil
}

// ListPairedClients returns all paired client device records ordered newest first.
func (s *Store) ListPairedClients(ctx context.Context) ([]PairedClient, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, client_name, client_platform, issued_at_ms, last_seen_at_ms, revoked
		FROM paired_clients
		ORDER BY issued_at_ms DESC, id ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("store: list paired clients: %w", err)
	}
	defer rows.Close()

	out := []PairedClient{}
	for rows.Next() {
		var (
			pc                  PairedClient
			issuedMs, lastSeenMs int64
			revoked             int
		)
		if err := rows.Scan(&pc.ID, &pc.ClientName, &pc.ClientPlatform, &issuedMs, &lastSeenMs, &revoked); err != nil {
			return nil, fmt.Errorf("store: scan paired client: %w", err)
		}
		pc.IssuedAt = time.UnixMilli(issuedMs).UTC()
		pc.LastSeenAt = time.UnixMilli(lastSeenMs).UTC()
		pc.Revoked = revoked != 0
		out = append(out, pc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate paired clients: %w", err)
	}
	return out, nil
}

// RevokePairedClient immediately revokes an issued remote client credential by ID
// and deletes any registered push devices bound to that paired client.
func (s *Store) RevokePairedClient(ctx context.Context, id string) error {
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin revoke paired client tx %q: %w", id, err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, "UPDATE paired_clients SET revoked = 1 WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("store: revoke paired client %q: %w", id, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrInvalidParams, "paired client not found", map[string]any{"client_id": id})
	}
	if trimmed := strings.TrimSpace(id); trimmed != "" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM push_devices WHERE paired_client_id = ?", trimmed); err != nil {
			return fmt.Errorf("store: delete push devices for revoked paired client %q: %w", id, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit revoke paired client %q: %w", id, err)
	}
	return nil
}

func marshalSourceContext(sc *protocol.SessionSourceContext) (string, error) {
	if sc == nil {
		return "", nil
	}
	b, err := json.Marshal(sc)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func unmarshalSourceContext(raw string) *protocol.SessionSourceContext {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var sc protocol.SessionSourceContext
	if err := json.Unmarshal([]byte(trimmed), &sc); err != nil {
		return nil
	}
	return &sc
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func randomHexID(prefix string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("store: generate random id: %w", err)
	}
	return prefix + hex.EncodeToString(b[:]), nil
}
