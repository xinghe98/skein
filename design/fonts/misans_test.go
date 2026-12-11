package fonts

import (
	"bytes"
	"encoding/binary"
	"testing"
	"unicode/utf16"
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
	var hasFvar, hasOS2 bool
	var nameTab []byte
	for i := 0; i < numTables; i++ {
		off := 12 + i*16
		if off+16 > len(data) {
			t.Fatalf("truncated SFNT table directory at entry %d", i)
		}
		tag := string(data[off : off+4])
		tabOff := int(binary.BigEndian.Uint32(data[off+8 : off+12]))
		tabLen := int(binary.BigEndian.Uint32(data[off+12 : off+16]))
		switch tag {
		case "fvar":
			hasFvar = true
		case "OS/2":
			hasOS2 = true
		case "name":
			if tabOff+tabLen <= len(data) {
				nameTab = data[tabOff : tabOff+tabLen]
			}
		}
	}
	if !hasFvar || !hasOS2 || len(nameTab) < 6 {
		t.Fatalf("MiSansVF() missing required SFNT tables: fvar=%t OS/2=%t nameLen=%d", hasFvar, hasOS2, len(nameTab))
	}

	// Verify FamilyMiSans matches the OpenType Windows English name[1] family
	// name verbatim so Windows DirectWrite never takes the alias-rewriting path.
	gotFamily := readWindowsEnglishName(nameTab, 1)
	if gotFamily != FamilyMiSans {
		t.Fatalf("MiSansVF() OpenType name[1] = %q, want FamilyMiSans = %q", gotFamily, FamilyMiSans)
	}
}

func readWindowsEnglishName(nameTab []byte, nameID uint16) string {
	count := int(binary.BigEndian.Uint16(nameTab[2:4]))
	strOff := int(binary.BigEndian.Uint16(nameTab[4:6]))
	for i := 0; i < count; i++ {
		rec := 6 + i*12
		if rec+12 > len(nameTab) {
			break
		}
		plat := binary.BigEndian.Uint16(nameTab[rec : rec+2])
		enc := binary.BigEndian.Uint16(nameTab[rec+2 : rec+4])
		lang := binary.BigEndian.Uint16(nameTab[rec+4 : rec+6])
		id := binary.BigEndian.Uint16(nameTab[rec+6 : rec+8])
		length := int(binary.BigEndian.Uint16(nameTab[rec+8 : rec+10]))
		off := int(binary.BigEndian.Uint16(nameTab[rec+10 : rec+12]))
		if id == nameID && plat == 3 && (enc == 1 || enc == 10) && lang == 0x0409 {
			start := strOff + off
			if start+length <= len(nameTab) && length%2 == 0 {
				u := make([]uint16, length/2)
				for j := range u {
					u[j] = binary.BigEndian.Uint16(nameTab[start+j*2 : start+j*2+2])
				}
				return string(utf16.Decode(u))
			}
		}
	}
	return ""
}
