package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestLoadMigrationsOrdersNumericallyAndRejectsDuplicates(t *testing.T) {
	fsys := fstest.MapFS{
		"migrations/010_later.sql":          {Data: []byte("SELECT 10;")},
		"migrations/002_lineage_index.sql":  {Data: []byte("SELECT 2;")},
		"migrations/001_init.sql":           {Data: []byte("SELECT 1;")},
		"migrations/003_source_context.sql": {Data: []byte("SELECT 3;")},
		"migrations/README.txt":             {Data: []byte("ignored")},
	}

	got, err := loadMigrations(fsys)
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	wantVersions := []int{1, 2, 3, 10}
	if len(got) != len(wantVersions) {
		t.Fatalf("expected %d migrations, got %d: %+v", len(wantVersions), len(got), got)
	}
	for i, want := range wantVersions {
		if got[i].version != want {
			t.Fatalf("migration[%d].version = %d, want %d (%s)", i, got[i].version, want, got[i].name)
		}
	}

	dupFS := fstest.MapFS{
		"migrations/001_init.sql":           {Data: []byte("SELECT 1;")},
		"migrations/002_lineage_index.sql":  {Data: []byte("SELECT 2;")},
		"migrations/002_source_context.sql": {Data: []byte("SELECT 2;")},
	}
	if _, err := loadMigrations(dupFS); err == nil || !strings.Contains(err.Error(), "duplicate migration version 2") {
		t.Fatalf("expected duplicate version error, got %v", err)
	}

	badFS := fstest.MapFS{
		"migrations/init.sql": {Data: []byte("SELECT 1;")},
	}
	if _, err := loadMigrations(badFS); err == nil {
		t.Fatal("expected error for migration filename without numeric prefix")
	}
}

func TestMigrateEnsuresLineageIndexWhenForeignVersion2AlreadyRecorded(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "foreign-v2.sqlite")

	// Simulate an existing DB created on another branch that recorded version 2
	// (e.g. 002_source_context.sql) without creating idx_sessions_parent.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer func() { _ = rawDB.Close() }()

	migrations, err := loadMigrations(migrationsFS)
	if err != nil || len(migrations) == 0 || migrations[0].version != 1 {
		t.Fatalf("loadMigrations embedded: len=%d err=%v", len(migrations), err)
	}
	if _, err := rawDB.ExecContext(ctx, migrations[0].sql); err != nil {
		t.Fatalf("apply 001_init.sql: %v", err)
	}
	nowMs := time.Now().UTC().UnixMilli()
	if _, err := rawDB.ExecContext(ctx, "INSERT INTO schema_migrations (version, applied_at_ms) VALUES (1, ?), (2, ?)", nowMs, nowMs); err != nil {
		t.Fatalf("seed schema_migrations v1+foreign v2: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, "ALTER TABLE sessions ADD COLUMN source_context_json TEXT NOT NULL DEFAULT ''"); err != nil {
		t.Fatalf("simulate foreign v2 column: %v", err)
	}

	var preIdx int
	if err := rawDB.QueryRowContext(ctx, "SELECT COUNT(1) FROM sqlite_master WHERE type = 'index' AND name = 'idx_sessions_parent'").Scan(&preIdx); err != nil {
		t.Fatalf("check pre-open index: %v", err)
	}
	if preIdx != 0 {
		t.Fatalf("expected idx_sessions_parent absent before store.Open, got %d", preIdx)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close rawDB: %v", err)
	}

	// Opening through store.Open must succeed and repair the missing idx_sessions_parent.
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open on foreign-v2 DB: %v", err)
	}
	defer func() { _ = st.Close() }()

	var postIdx int
	if err := st.readDB.QueryRowContext(ctx, "SELECT COUNT(1) FROM sqlite_master WHERE type = 'index' AND name = 'idx_sessions_parent'").Scan(&postIdx); err != nil {
		t.Fatalf("check post-open index: %v", err)
	}
	if postIdx != 1 {
		t.Fatalf("expected idx_sessions_parent to be created by idempotent guard, got count=%d", postIdx)
	}
}
