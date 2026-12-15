// Package fonts embeds the single-source Geist variable typeface shared by
// skein desktop (via Go embed) and mobile (via Gradle assets / Xcode bundle
// referencing design/fonts/ttf/GeistVF.ttf directly without duplicating the
// binary in Git).
//
// Geist covers Latin, digits, and technical UI symbols across the standard CSS
// weight range (100..900), while CJK falls back cleanly to each platform's
// native system CJK typeface (Noto Sans SC / Microsoft YaHei UI on Windows,
// PingFang SC on macOS/iOS, Noto Sans CJK on Linux/Android) with smooth weights.
//
// This package intentionally has zero GUI or engine dependencies so headless
// packages (cmd/skeind, pkg/*, internal/*) never import or embed font bytes.
package fonts

import _ "embed"

const (
	// FamilyGeist is the exact OpenType name[1] family name inside GeistVF.ttf.
	// Registering the variable font under its native family name (rather than an
	// alias) keeps Windows DirectWrite on IDWriteFontSetBuilder1::AddFontFile.
	FamilyGeist = "Geist"
	// AssetFileName is the filename of the canonical bundled variable typeface.
	AssetFileName = "GeistVF.ttf"
)

//go:embed ttf/GeistVF.ttf
var geistVF []byte

// GeistVF returns the read-only embedded bytes of the Geist variable TrueType
// font (design/fonts/ttf/GeistVF.ttf, SIL Open Font License 1.1). Callers must
// treat the returned slice as immutable because platform font loaders may pin
// it in place.
func GeistVF() []byte {
	return geistVF
}
