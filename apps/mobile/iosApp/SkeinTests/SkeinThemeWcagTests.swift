import XCTest
@testable import SkeinApp

final class SkeinThemeWcagTests: XCTestCase {
    func testAllSixPalettesExistAndHaveUniqueIds() {
        let palettes = SkeinWidgetPalette.allPalettes
        XCTAssertEqual(palettes.count, 6)
        let ids = Set(palettes.map(\.id))
        XCTAssertEqual(ids.count, 6)
    }

    func testAllPalettesMeetWcagAAContrast() {
        let minRatio = SkeinWidgetTokens.wcagAAMinContrast
        XCTAssertGreaterThanOrEqual(minRatio, 4.5)

        for palette in SkeinWidgetPalette.allPalettes {
            let bg = tryUnwrap(palette.hexByRole["background"], label: "\(palette.id).background")
            let surface = tryUnwrap(palette.hexByRole["surface"], label: "\(palette.id).surface")
            let text = tryUnwrap(palette.hexByRole["text"], label: "\(palette.id).text")
            let textMuted = tryUnwrap(palette.hexByRole["text_muted"], label: "\(palette.id).text_muted")
            let accent = tryUnwrap(palette.hexByRole["accent"], label: "\(palette.id).accent")
            let accentText = tryUnwrap(palette.hexByRole["accent_text"], label: "\(palette.id).accent_text")

            let textOnBg = SkeinWcag.contrastRatio(hexA: text, hexB: bg)
            let textOnSurface = SkeinWcag.contrastRatio(hexA: text, hexB: surface)
            let mutedOnBg = SkeinWcag.contrastRatio(hexA: textMuted, hexB: bg)
            let mutedOnSurface = SkeinWcag.contrastRatio(hexA: textMuted, hexB: surface)
            let accentTextOnAccent = SkeinWcag.contrastRatio(hexA: accentText, hexB: accent)

            XCTAssertGreaterThanOrEqual(
                textOnBg,
                minRatio,
                "\(palette.id): text (\(text)) on background (\(bg)) contrast \(textOnBg) < \(minRatio)"
            )
            XCTAssertGreaterThanOrEqual(
                textOnSurface,
                minRatio,
                "\(palette.id): text (\(text)) on surface (\(surface)) contrast \(textOnSurface) < \(minRatio)"
            )
            XCTAssertGreaterThanOrEqual(
                mutedOnBg,
                minRatio,
                "\(palette.id): text_muted (\(textMuted)) on background (\(bg)) contrast \(mutedOnBg) < \(minRatio)"
            )
            XCTAssertGreaterThanOrEqual(
                mutedOnSurface,
                minRatio,
                "\(palette.id): text_muted (\(textMuted)) on surface (\(surface)) contrast \(mutedOnSurface) < \(minRatio)"
            )
            XCTAssertGreaterThanOrEqual(
                accentTextOnAccent,
                minRatio,
                "\(palette.id): accent_text (\(accentText)) on accent (\(accent)) contrast \(accentTextOnAccent) < \(minRatio)"
            )
        }
    }

    func testAllPalettesMeetWcagNonTextControlBorderContrast() {
        let minNonTextRatio = 3.0
        for palette in SkeinWidgetPalette.allPalettes {
            let borderControl = tryUnwrap(palette.hexByRole["border_control"], label: "\(palette.id).border_control")
            for bgKey in ["background", "surface", "surface_inset", "surface_hover"] {
                let bg = tryUnwrap(palette.hexByRole[bgKey], label: "\(palette.id).\(bgKey)")
                let ratio = SkeinWcag.contrastRatio(hexA: borderControl, hexB: bg)
                XCTAssertGreaterThanOrEqual(
                    ratio,
                    minNonTextRatio,
                    "\(palette.id): border_control (\(borderControl)) on \(bgKey) (\(bg)) contrast \(ratio) < \(minNonTextRatio) (WCAG 1.4.11)"
                )
            }
        }
    }

    private func tryUnwrap(_ value: String?, label: String) -> String {
        guard let value, !value.isEmpty else {
            XCTFail("Missing hexByRole entry: \(label)")
            return "#000000"
        }
        return value
    }
}
