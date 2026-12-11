// Package fonts embeds the single-source MiSans variable typeface shared by
// skein desktop (via Go embed) and mobile (via Gradle assets / Xcode bundle
// referencing design/fonts/ttf/MiSansVF.ttf directly without duplicating the
// binary in Git).
//
// This package intentionally has zero GUI or engine dependencies so headless
// packages (cmd/skeind, pkg/*, internal/*) never import or embed font bytes.
package fonts

import _ "embed"

const (
	// FamilyMiSans is the exact OpenType name[1] family name inside MiSansVF.ttf.
	// Registering the variable font under its native family name (rather than an
	// alias) keeps Windows DirectWrite on IDWriteFontSetBuilder1::AddFontFile
	// instead of AddFontFaceReference, preventing mixed-weight CJK corruption on
	// Semibold (600) glyphs.
	FamilyMiSans = "MiSans VF"
	// AssetFileName is the filename of the canonical bundled variable typeface.
	AssetFileName = "MiSansVF.ttf"
)

//go:embed ttf/MiSansVF.ttf
var miSansVF []byte

// MiSansVF returns the read-only embedded bytes of the official MiSans variable
// TrueType font (design/fonts/ttf/MiSansVF.ttf). Callers must treat the
// returned slice as immutable because platform font loaders may pin it in place.
func MiSansVF() []byte {
	return miSansVF
}
