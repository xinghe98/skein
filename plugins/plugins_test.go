package plugins

import (
	"slices"
	"strings"
	"testing"
)

func TestBuiltinPluginsMetadataAndOrder(t *testing.T) {
	list, err := BuiltinPlugins()
	if err != nil {
		t.Fatalf("BuiltinPlugins() error: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("len(BuiltinPlugins()) = %d, want 2", len(list))
	}

	gotIDs := []string{list[0].Manifest.ID, list[1].Manifest.ID}
	wantIDs := []string{"flash", "which-key"}
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("BuiltinPlugins() order = %v, want %v", gotIDs, wantIDs)
	}

	for _, bp := range list {
		m := bp.Manifest
		if strings.TrimSpace(m.ID) == "" {
			t.Fatalf("plugin has empty ID: %+v", bp)
		}
		if strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.NameZh) == "" {
			t.Fatalf("plugin %q missing bilingual name: Name=%q NameZh=%q", m.ID, m.Name, m.NameZh)
		}
		if strings.TrimSpace(m.Version) == "" {
			t.Fatalf("plugin %q missing version", m.ID)
		}
		if strings.TrimSpace(m.Source) == "" {
			t.Fatalf("plugin %q missing source", m.ID)
		}
		if strings.TrimSpace(m.Description) == "" || strings.TrimSpace(m.DescriptionZh) == "" {
			t.Fatalf("plugin %q missing bilingual description: Description=%q DescriptionZh=%q", m.ID, m.Description, m.DescriptionZh)
		}
		if !m.DefaultEnabled {
			t.Fatalf("plugin %q DefaultEnabled = false, want true", m.ID)
		}
		if m.Entry != "init.lua" {
			t.Fatalf("plugin %q Entry = %q, want init.lua", m.ID, m.Entry)
		}
		if len(m.ProvidesActions) == 0 {
			t.Fatalf("plugin %q ProvidesActions is empty", m.ID)
		}
		if strings.TrimSpace(bp.Script) == "" {
			t.Fatalf("plugin %q Script is empty", m.ID)
		}
		wantPath := "builtin://plugins/" + m.ID + "/init.lua"
		if bp.ScriptPath != wantPath {
			t.Fatalf("plugin %q ScriptPath = %q, want %q", m.ID, bp.ScriptPath, wantPath)
		}
	}

	if !slices.Equal(list[0].Manifest.ProvidesActions, []string{"nav.flash"}) {
		t.Fatalf("flash ProvidesActions = %v, want [nav.flash]", list[0].Manifest.ProvidesActions)
	}
	if !slices.Equal(list[1].Manifest.ProvidesActions, []string{"whichkey.show"}) {
		t.Fatalf("which-key ProvidesActions = %v, want [whichkey.show]", list[1].Manifest.ProvidesActions)
	}
	if !strings.Contains(list[0].Script, "skein.flash.configure") {
		t.Fatalf("flash Script missing skein.flash.configure call")
	}
	if !strings.Contains(list[1].Script, "skein.whichkey.configure") {
		t.Fatalf("which-key Script missing skein.whichkey.configure call")
	}

	// Verify defensive copy semantics on ProvidesActions.
	list[0].Manifest.ProvidesActions[0] = "mutated"
	fresh, ok := LookupBuiltin("flash")
	if !ok {
		t.Fatal("LookupBuiltin(flash) = false, want true")
	}
	if fresh.Manifest.ProvidesActions[0] != "nav.flash" {
		t.Fatalf("LookupBuiltin returned mutated ProvidesActions: %v", fresh.Manifest.ProvidesActions)
	}
}

func TestLookupBuiltinCaseInsensitive(t *testing.T) {
	cases := []struct {
		query  string
		wantID string
		wantOK bool
	}{
		{query: "flash", wantID: "flash", wantOK: true},
		{query: "FLASH", wantID: "flash", wantOK: true},
		{query: "  FlAsH  ", wantID: "flash", wantOK: true},
		{query: "which-key", wantID: "which-key", wantOK: true},
		{query: "Which-Key", wantID: "which-key", wantOK: true},
		{query: "", wantID: "", wantOK: false},
		{query: "unknown", wantID: "", wantOK: false},
	}

	for _, tc := range cases {
		bp, ok := LookupBuiltin(tc.query)
		if ok != tc.wantOK {
			t.Errorf("LookupBuiltin(%q) ok = %v, want %v", tc.query, ok, tc.wantOK)
			continue
		}
		if ok && bp.Manifest.ID != tc.wantID {
			t.Errorf("LookupBuiltin(%q) ID = %q, want %q", tc.query, bp.Manifest.ID, tc.wantID)
		}
	}
}
