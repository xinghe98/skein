package mobile

import (
	"runtime/debug"
	"testing"
)

func TestMobileMemoryPolicyForOS(t *testing.T) {
	for _, goos := range []string{"android", "ios"} {
		limit, gc, enabled := mobileMemoryPolicyForOS(goos)
		if !enabled {
			t.Fatalf("expected mobile memory policy enabled for %s", goos)
		}
		if limit != 192<<20 {
			t.Fatalf("unexpected memory limit for %s: %d", goos, limit)
		}
		if gc != 100 {
			t.Fatalf("unexpected GOGC for %s: %d", goos, gc)
		}
	}
	for _, goos := range []string{"windows", "darwin", "linux"} {
		limit, gc, enabled := mobileMemoryPolicyForOS(goos)
		if enabled || limit != 0 || gc != 0 {
			t.Fatalf("expected disabled policy for %s, got (%d, %d, %v)", goos, limit, gc, enabled)
		}
	}
}

func TestApplyMobileMemoryPolicyEnvOverrides(t *testing.T) {
	oldLimit := debug.SetMemoryLimit(55 << 20)
	oldGC := debug.SetGCPercent(33)
	t.Cleanup(func() {
		debug.SetMemoryLimit(oldLimit)
		debug.SetGCPercent(oldGC)
	})

	// Explicit env values must never be overwritten by mobile defaults (limit stays 55 MiB, GC stays 33).
	applyMobileMemoryPolicyForOS("android", "64MiB", "25")
	if prev := debug.SetMemoryLimit(55 << 20); prev != 55<<20 {
		t.Fatalf("explicit GOMEMLIMIT overwritten: got limit %d", prev)
	}
	if prev := debug.SetGCPercent(33); prev != 33 {
		t.Fatalf("explicit GOGC overwritten: got GC %d", prev)
	}

	// Missing env values on mobile apply mobile defaults (192 MiB soft limit, GOGC 100).
	debug.SetMemoryLimit(1 << 20)
	debug.SetGCPercent(50)
	applyMobileMemoryPolicyForOS("ios", "", "")
	if prev := debug.SetMemoryLimit(123 << 20); prev != 192<<20 {
		t.Fatalf("expected mobile default memory limit %d, got %d", 192<<20, prev)
	}
	if prev := debug.SetGCPercent(80); prev != 100 {
		t.Fatalf("expected mobile default GOGC 100, got %d", prev)
	}

	// Non-mobile targets must not touch runtime settings at all.
	applyMobileMemoryPolicyForOS("linux", "", "")
	if prev := debug.SetMemoryLimit(123 << 20); prev != 123<<20 {
		t.Fatalf("non-mobile target changed memory limit: %d", prev)
	}
	if prev := debug.SetGCPercent(80); prev != 80 {
		t.Fatalf("non-mobile target changed GOGC: %d", prev)
	}
}
