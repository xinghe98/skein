package qrcode

import (
	"strings"
	"testing"
)

func TestEncodeBasicAndFinderPatterns(t *testing.T) {
	m, err := Encode([]byte(`{"schema_version":"1","one_time_code":"SKN-2345-6789"}`))
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if m.Version < 1 || m.Size != m.Version*4+17 {
		t.Fatalf("unexpected QR dimensions: version=%d size=%d", m.Version, m.Size)
	}
	if len(m.Modules) != m.Size*m.Size {
		t.Fatalf("len(Modules)=%d, want %d", len(m.Modules), m.Size*m.Size)
	}
	// Top-left 7x7 finder outer border and 3x3 center must be dark.
	if !m.At(0, 0) || !m.At(6, 0) || !m.At(0, 6) || !m.At(3, 3) {
		t.Fatalf("top-left finder pattern corrupted")
	}
	if m.At(1, 1) || m.At(7, 0) || m.At(0, 7) {
		t.Fatalf("top-left finder white ring/separator corrupted")
	}
	// Out-of-bounds must safely return false.
	if m.At(-1, 0) || m.At(m.Size, 0) || m.At(0, m.Size) {
		t.Fatalf("out-of-bounds At() should be false")
	}
}

func TestEncodePayloadTooLarge(t *testing.T) {
	oversized := make([]byte, 900)
	if _, err := Encode(oversized); err == nil {
		t.Fatal("expected error for oversized payload")
	}
}

func TestRenderTerminalDimensionsAndQuietZone(t *testing.T) {
	m, err := Encode([]byte("https://skein.local/pair"))
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	quiet := 2
	rendered := m.RenderTerminal(quiet, true)
	lines := strings.Split(strings.TrimSuffix(rendered, "\n"), "\n")
	wantLines := (m.Size + quiet*2 + 1) / 2
	if len(lines) != wantLines {
		t.Fatalf("rendered lines=%d, want %d", len(lines), wantLines)
	}
	wantCols := m.Size + quiet*2
	for i, line := range lines {
		if got := len([]rune(line)); got != wantCols {
			t.Fatalf("line %d rune width=%d, want %d", i, got, wantCols)
		}
	}
	// Top quiet zone row in inverted mode must be solid bright foreground blocks.
	if lines[0] != strings.Repeat("█", wantCols) {
		t.Fatalf("expected inverted top quiet zone to be solid blocks, got %q", lines[0])
	}
}
