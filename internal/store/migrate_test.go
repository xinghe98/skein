package store

import (
	"strings"
	"testing"
	"testing/fstest"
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
