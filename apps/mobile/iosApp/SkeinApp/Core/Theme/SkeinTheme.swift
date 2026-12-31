import CoreText
import Foundation
import SwiftUI

// MARK: - Theme ID (Synced with SkeinWidgetColorsGen.swift & design/tokens.json)

public enum SkeinThemeId: String, Codable, Sendable, CaseIterable, Identifiable {
    case skeinDark = "skein_dark"
    case everforest = "everforest"
    case gruvbox = "gruvbox"
    case skeinLight = "skein_light"
    case duskDark = "dusk_dark"
    case duskLight = "dusk_light"

    public var id: String { rawValue }

    public var palette: SkeinWidgetPalette {
        SkeinWidgetPalette.forThemeId(rawValue)
    }

    public var isDark: Bool {
        palette.isDark
    }

    public static func fromId(_ raw: String?) -> SkeinThemeId {
        let normalized = (raw ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines)
            .lowercased()
            .replacingOccurrences(of: " ", with: "_")
            .replacingOccurrences(of: "-", with: "_")
        switch normalized {
        case "skein_dark", "skeindark": return .skeinDark
        case "everforest": return .everforest
        case "gruvbox": return .gruvbox
        case "skein_light", "skeinlight": return .skeinLight
        case "dusk_dark", "duskdark": return .duskDark
        case "dusk_light", "dusklight": return .duskLight
        default: return .duskLight
        }
    }
}

// MARK: - SwiftUI Palette Environment

private struct SkeinPaletteEnvironmentKey: EnvironmentKey {
    static let defaultValue: SkeinWidgetPalette = .skeinDark
}

public extension EnvironmentValues {
    var skeinPalette: SkeinWidgetPalette {
        get { self[SkeinPaletteEnvironmentKey.self] }
        set { self[SkeinPaletteEnvironmentKey.self] = newValue }
    }
}

// MARK: - Geist Variable Font Registration & Helpers

public enum SkeinFonts: Sendable {
    private final class RegistryState: @unchecked Sendable {
        let lock = NSLock()
        var didAttemptRegistration = false
        var registeredFamilyName: String?
    }

    private static let state = RegistryState()

    public static func registerBundledFontIfNeeded() {
        state.lock.lock()
        defer { state.lock.unlock() }
        guard !state.didAttemptRegistration else { return }
        state.didAttemptRegistration = true

        guard let url = Bundle.main.url(forResource: "GeistVF", withExtension: "ttf") else {
            return
        }
        CTFontManagerRegisterFontsForURL(url as CFURL, .process, nil)
        if let descriptors = CTFontManagerCreateFontDescriptorsFromURL(url as CFURL) as? [CTFontDescriptor],
           let first = descriptors.first,
           let family = CTFontDescriptorCopyAttribute(first, kCTFontFamilyNameAttribute) as? String,
           !family.isEmpty {
            state.registeredFamilyName = family
        } else {
            state.registeredFamilyName = SkeinWidgetTokens.uiFontFamily
        }
    }

    static var activeFamilyName: String? {
        registerBundledFontIfNeeded()
        state.lock.lock()
        defer { state.lock.unlock() }
        return state.registeredFamilyName
    }
}

public extension Font {
    static func skein(size: CGFloat, weight: Font.Weight = .regular) -> Font {
        if let family = SkeinFonts.activeFamilyName {
            return Font.custom(family, size: size).weight(weight)
        }
        return Font.system(size: size, weight: weight, design: .default)
    }

    static func skeinMono(size: CGFloat, weight: Font.Weight = .regular) -> Font {
        Font.system(size: size, weight: weight, design: .monospaced)
    }
}

// MARK: - Primary & Secondary Button Color Helpers

public struct SkeinButtonColors: Sendable, Equatable {
    public let background: Color
    public let pressedBackground: Color
    public let foreground: Color
    public let border: Color
}

public extension SkeinWidgetPalette {
    var primaryButtonColors: SkeinButtonColors {
        if isDark {
            return SkeinButtonColors(
                background: SkeinWidgetTokens.primaryBtnDarkBg,
                pressedBackground: SkeinWidgetTokens.primaryBtnDarkActiveBg,
                foreground: SkeinWidgetTokens.primaryBtnDarkText,
                border: SkeinWidgetTokens.primaryBtnDarkBg
            )
        }
        return SkeinButtonColors(
            background: SkeinWidgetTokens.primaryBtnLightBg,
            pressedBackground: SkeinWidgetTokens.primaryBtnLightActiveBg,
            foreground: SkeinWidgetTokens.primaryBtnLightText,
            border: SkeinWidgetTokens.primaryBtnLightBg
        )
    }

    var secondaryButtonColors: SkeinButtonColors {
        SkeinButtonColors(
            background: surface,
            pressedBackground: surfaceHover,
            foreground: text,
            border: borderSubtle
        )
    }

    var activeControlTint: Color {
        if isDark { return accent }
        return SkeinWidgetTokens.primaryBtnLightBg
    }

    var activeBorderWidth: CGFloat {
        isDark ? SkeinWidgetTokens.borderActiveDark : SkeinWidgetTokens.borderActiveLight
    }

    var glyphStrokeWidth: CGFloat {
        isDark ? SkeinWidgetTokens.glyphStrokeDark : SkeinWidgetTokens.glyphStrokeLight
    }
}

// MARK: - 9 Risk Boundary Semantic Styling

public struct SkeinRiskBoundaryStyle: Sendable, Equatable {
    public let boundary: String
    public let titleKey: String
    public let symbolName: String
    public let color: Color
}

public extension SkeinWidgetPalette {
    func riskBoundaryStyle(for boundary: String) -> SkeinRiskBoundaryStyle {
        let norm = boundary.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        switch norm {
        case ProtocolConstants.boundaryWorkspaceWrite:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_workspace_write,
                symbolName: "pencil.line",
                color: statusInfo
            )
        case ProtocolConstants.boundaryOutsideWorkspace:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_outside_workspace,
                symbolName: "folder.badge.questionmark",
                color: badgeWarning
            )
        case ProtocolConstants.boundaryNetwork:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_network,
                symbolName: "network",
                color: statusRelay
            )
        case ProtocolConstants.boundarySecrets:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_secrets,
                symbolName: "key.fill",
                color: badgeDeletion
            )
        case ProtocolConstants.boundaryDestructiveGit:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_destructive_git,
                symbolName: "exclamationmark.triangle.fill",
                color: badgeDeletion
            )
        case ProtocolConstants.boundaryPeerWake:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_peer_wake,
                symbolName: "bell.badge",
                color: statusSteer
            )
        case ProtocolConstants.boundaryPeerSpawn:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_peer_spawn,
                symbolName: "person.2.badge.plus",
                color: colleague2
            )
        case ProtocolConstants.boundaryQuestion:
            return SkeinRiskBoundaryStyle(
                boundary: norm,
                titleKey: SkeinStr.approval_boundary_question,
                symbolName: "questionmark.bubble",
                color: accent
            )
        default:
            return SkeinRiskBoundaryStyle(
                boundary: ProtocolConstants.boundaryCommand,
                titleKey: SkeinStr.approval_boundary_command,
                symbolName: "terminal",
                color: badgeWarning
            )
        }
    }

    func colleagueColor(index: Int) -> Color {
        switch ((index % 4) + 4) % 4 {
        case 0: return colleague1
        case 1: return colleague2
        case 2: return colleague3
        default: return colleague4
        }
    }
}

// MARK: - WCAG 2.1 Contrast Utilities

public enum SkeinWcag: Sendable {
    public static func contrastRatio(hexA: String, hexB: String) -> Double {
        guard let la = relativeLuminance(hex: hexA),
              let lb = relativeLuminance(hex: hexB) else {
            return 1.0
        }
        let lighter = max(la, lb)
        let darker = min(la, lb)
        return (lighter + 0.05) / (darker + 0.05)
    }

    public static func relativeLuminance(hex: String) -> Double? {
        guard let (r, g, b) = parseHexRGB(hex) else { return nil }
        func channel(_ v: Double) -> Double {
            v <= 0.03928 ? v / 12.92 : pow((v + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b)
    }

    private static func parseHexRGB(_ raw: String) -> (Double, Double, Double)? {
        var cleaned = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        if cleaned.hasPrefix("#") { cleaned.removeFirst() }
        if cleaned.lowercased().hasPrefix("0x") { cleaned.removeFirst(2) }
        guard cleaned.count == 6 || cleaned.count == 8,
              let value = UInt64(cleaned, radix: 16) else {
            return nil
        }
        let rgb = cleaned.count == 8 ? (value & 0xFFFFFF) : value
        let r = Double((rgb >> 16) & 0xFF) / 255.0
        let g = Double((rgb >> 8) & 0xFF) / 255.0
        let b = Double(rgb & 0xFF) / 255.0
        return (r, g, b)
    }
}

// MARK: - Reduced-Motion Aware Motion Primitives

public enum SkeinMotion: Sendable {
    public static var easeOutQuint: Animation {
        Animation.timingCurve(
            SkeinWidgetTokens.motionEaseOutQuintX1,
            SkeinWidgetTokens.motionEaseOutQuintY1,
            SkeinWidgetTokens.motionEaseOutQuintX2,
            SkeinWidgetTokens.motionEaseOutQuintY2,
            duration: SkeinWidgetTokens.motionFastSeconds
        )
    }

    public static var easeOutExpoModal: Animation {
        Animation.timingCurve(
            SkeinWidgetTokens.motionEaseOutExpoX1,
            SkeinWidgetTokens.motionEaseOutExpoY1,
            SkeinWidgetTokens.motionEaseOutExpoX2,
            SkeinWidgetTokens.motionEaseOutExpoY2,
            duration: SkeinWidgetTokens.motionModalSeconds
        )
    }

    public static func micro(reduceMotion: Bool) -> Animation? {
        reduceMotion ? nil : Animation.easeOut(duration: SkeinWidgetTokens.motionMicroSeconds)
    }

    public static func content(reduceMotion: Bool) -> Animation? {
        reduceMotion ? nil : Animation.easeOut(duration: SkeinWidgetTokens.motionContentSeconds)
    }

    public static func modal(reduceMotion: Bool) -> Animation? {
        reduceMotion ? nil : easeOutExpoModal
    }

    public static func fast(reduceMotion: Bool) -> Animation? {
        reduceMotion ? nil : easeOutQuint
    }
}

// MARK: - Terminal ANSI Color Mapping (Theme Layer)

public extension SkeinWidgetPalette {
    /// Maps a 0-based ANSI color index (0...255) to a SwiftUI Color.
    /// Indices 0...15 reuse theme semantic tokens; 16...231 use the xterm 6x6x6 cube;
    /// 232...255 use the xterm grayscale ramp.
    func ansiIndexedColor(_ index: Int) -> Color {
        switch index {
        case 0: return textMuted
        case 1: return badgeDeletion
        case 2: return badgeAddition
        case 3: return badgeWarning
        case 4: return statusInfo
        case 5: return statusSteer
        case 6: return statusRelay
        case 7: return text
        case 8: return textMuted.opacity(0.85)
        case 9: return badgeDeletion
        case 10: return badgeSuccess
        case 11: return effortHigh
        case 12: return statusInfo
        case 13: return accent
        case 14: return effortMedium
        case 15: return text
        case 16...231:
            let cube = index - 16
            let r = cube / 36
            let g = (cube / 6) % 6
            let b = cube % 6
            let lr = r == 0 ? 0 : 55 + 40 * r
            let lg = g == 0 ? 0 : 55 + 40 * g
            let lb = b == 0 ? 0 : 55 + 40 * b
            return Self.srgbComponentColor(lr, lg, lb)
        case 232...255:
            let level = 8 + 10 * (index - 232)
            return Self.srgbComponentColor(level, level, level)
        default:
            return text
        }
    }

    /// Resolves foreground and optional background colors for an ANSI span style.
    /// `background == nil` means default/transparent background (never paint black for nil).
    func ansiSpanColors(_ style: AnsiStyle) -> (foreground: Color, background: Color?) {
        let baseFg: Color = {
            if let rgb = style.fgRGB {
                return Self.srgbComponentColor(rgb.r, rgb.g, rgb.b)
            }
            if let idx = style.fgColorIndex {
                return ansiIndexedColor(idx)
            }
            return text
        }()
        let baseBg: Color? = {
            if let rgb = style.bgRGB {
                return Self.srgbComponentColor(rgb.r, rgb.g, rgb.b)
            }
            if let idx = style.bgColorIndex {
                return ansiIndexedColor(idx)
            }
            return nil
        }()

        var fg: Color
        var bg: Color?
        if style.inverse {
            fg = baseBg ?? background
            bg = baseFg
        } else {
            fg = baseFg
            bg = baseBg
        }
        if style.dim {
            fg = fg.opacity(0.75)
        }
        return (fg, bg)
    }

    private static func srgbComponentColor(_ r: Int, _ g: Int, _ b: Int) -> Color {
        Color(
            .sRGB,
            red: Double(min(max(r, 0), 255)) / 255.0,
            green: Double(min(max(g, 0), 255)) / 255.0,
            blue: Double(min(max(b, 0), 255)) / 255.0,
            opacity: 1.0
        )
    }
}
