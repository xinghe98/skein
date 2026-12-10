package gui

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
)

func primaryFontFamily(stack string) string {
	head, _, _ := strings.Cut(stack, ",")
	return strings.TrimSpace(head)
}

func TestEnsureBuiltinFontsRegisteredIdempotentAndVisible(t *testing.T) {
	wantFamily := GeneratedMetrics().Typography.UIFontFamily
	if wantFamily == "" {
		t.Fatal("GeneratedMetrics().Typography.UIFontFamily is empty")
	}

	if err := EnsureBuiltinFontsRegistered(); err != nil {
		t.Fatalf("first EnsureBuiltinFontsRegistered() failed: %v", err)
	}
	if err := EnsureBuiltinFontsRegistered(); err != nil {
		t.Fatalf("second EnsureBuiltinFontsRegistered() failed: %v", err)
	}

	// Verify concurrent idempotent calls are race-free.
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- EnsureBuiltinFontsRegistered()
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent EnsureBuiltinFontsRegistered() failed: %v", err)
		}
	}

	found := false
	for _, ff := range ui.FontFamilies() {
		if strings.EqualFold(ff.Name, wantFamily) && ff.Registered {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("ui.FontFamilies() does not contain registered family %q", wantFamily)
	}
}

func TestBuiltinAndCustomThemesUseBundledMiSansPrimaryFont(t *testing.T) {
	wantFamily := GeneratedMetrics().Typography.UIFontFamily
	if wantFamily == "" {
		t.Fatal("GeneratedMetrics().Typography.UIFontFamily is empty")
	}

	builtins := BuiltinThemes()
	if len(builtins) != 6 {
		t.Fatalf("len(BuiltinThemes()) = %d, want 6", len(builtins))
	}
	for _, th := range builtins {
		if th.UI == nil {
			t.Fatalf("builtin theme %q has nil UI theme", th.Name)
		}
		if !strings.HasPrefix(th.UI.Font, wantFamily) || primaryFontFamily(th.UI.Font) != wantFamily {
			t.Errorf("builtin theme %q UI.Font = %q, want primary family %q", th.Name, th.UI.Font, wantFamily)
		}
	}

	customDir := t.TempDir()
	files := map[string]string{
		"custom_dark.toml":  "name = \"Custom MiSans Dark\"\ndark = true\n",
		"custom_light.toml": "name = \"Custom MiSans Light\"\ndark = false\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(customDir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	customThemes, diags := LoadCustomThemes(customDir)
	if len(diags) > 0 {
		t.Fatalf("LoadCustomThemes returned unexpected diagnostics: %+v", diags)
	}
	if len(customThemes) != len(files) {
		t.Fatalf("len(LoadCustomThemes) = %d, want %d", len(customThemes), len(files))
	}
	for _, th := range customThemes {
		if th.UI == nil {
			t.Fatalf("custom theme %q has nil UI theme", th.Name)
		}
		if !strings.HasPrefix(th.UI.Font, wantFamily) || primaryFontFamily(th.UI.Font) != wantFamily {
			t.Errorf("custom theme %q UI.Font = %q, want primary family %q", th.Name, th.UI.Font, wantFamily)
		}
	}
}
