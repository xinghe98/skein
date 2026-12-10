package fonts

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestMiSansVFEmbeddedValidVariableTrueType(t *testing.T) {
	data := MiSansVF()
	if len(data) < 1<<20 {
		t.Fatalf("MiSansVF() size = %d bytes, expected full CJK variable font (>1 MB)", len(data))
	}
	// TrueType SFNT magic: 0x00010000
	if !bytes.Equal(data[:4], []byte{0x00, 0x01, 0x00, 0x00}) {
		t.Fatalf("MiSansVF() SFNT header = %x, want 00010000 (TrueType)", data[:4])
	}

	numTables := int(binary.BigEndian.Uint16(data[4:6]))
	var hasFvar, hasOS2, hasName bool
	for i := 0; i < numTables; i++ {
		off := 12 + i*16
		if off+16 > len(data) {
			t.Fatalf("truncated SFNT table directory at entry %d", i)
		}
		tag := string(data[off : off+4])
		switch tag {
		case "fvar":
			hasFvar = true
		case "OS/2":
			hasOS2 = true
		case "name":
			hasName = true
		}
	}
	if !hasFvar || !hasOS2 || !hasName {
		t.Fatalf("MiSansVF() missing required SFNT tables: fvar=%t OS/2=%t name=%t", hasFvar, hasOS2, hasName)
	}
}
