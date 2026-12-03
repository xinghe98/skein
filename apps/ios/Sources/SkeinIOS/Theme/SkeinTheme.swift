import SwiftUI

public enum SkeinThemeID: String, CaseIterable, Identifiable, Codable, Sendable {
    case t3Dark = "T3 Dark"
    case t3Light = "T3 Light"
    case everforest = "Everforest"
    case gruvbox = "Gruvbox"

    public var id: String { rawValue }
    public var displayName: String { rawValue }

    public var palette: SkeinPalette {
        switch self {
        case .t3Dark:
            return .t3Dark
        case .t3Light:
            return .t3Light
        case .everforest:
            return .everforest
        case .gruvbox:
            return .gruvbox
        }
    }
}

public struct SkeinPalette: Sendable, Equatable {
    public let id: SkeinThemeID
    public let isDark: Bool
    public let accent: Color
    public let accentText: Color
    public let background: Color
    public let surface: Color
    public let surfaceHover: Color
    public let border: Color
    public let text: Color
    public let textMuted: Color
    public let sidebarBg: Color
    public let headerBg: Color
    public let composerBg: Color
    public let statusNormal: Color
    public let statusInsert: Color
    public let statusTerm: Color
    public let statusVisual: Color
    public let statusCommand: Color
    public let statusOverlay: Color
    public let statusPillText: Color
    public let flashLabelBg: Color
    public let flashLabelFg: Color
    public let badgeSuccess: Color
    public let badgeWarning: Color
    public let badgeAddition: Color
    public let badgeDeletion: Color

    public let cornerRadius: CGFloat = 8
    public let borderWidth: CGFloat = 1

    public static let t3Dark = SkeinPalette(
        id: .t3Dark,
        isDark: true,
        accent: Color(hex: "#939dff"),
        accentText: Color.contrastInk(against: "#939dff"),
        background: Color(hex: "#0f1115"),
        surface: Color(hex: "#181b22"),
        surfaceHover: Color(hex: "#20242e"),
        border: Color(hex: "#272b36"),
        text: Color(hex: "#e6e9ef"),
        textMuted: Color(hex: "#949cb0"),
        sidebarBg: Color(hex: "#0b0d11"),
        headerBg: Color(hex: "#12151c"),
        composerBg: Color(hex: "#171a23"),
        statusNormal: Color(hex: "#4f46e5"),
        statusInsert: Color(hex: "#10b981"),
        statusTerm: Color(hex: "#f59e0b"),
        statusVisual: Color(hex: "#c084fc"),
        statusCommand: Color(hex: "#22d3ee"),
        statusOverlay: Color(hex: "#60a5fa"),
        statusPillText: Color(hex: "#ffffff"),
        flashLabelBg: Color(hex: "#f59e0b"),
        flashLabelFg: Color(hex: "#0b0d11"),
        badgeSuccess: Color(hex: "#4ade80"),
        badgeWarning: Color(hex: "#fbbf24"),
        badgeAddition: Color(hex: "#34d399"),
        badgeDeletion: Color(hex: "#f87171")
    )

    public static let t3Light = SkeinPalette(
        id: .t3Light,
        isDark: false,
        accent: Color(hex: "#4338ca"),
        accentText: Color.contrastInk(against: "#4338ca"),
        background: Color(hex: "#f8fafc"),
        surface: Color(hex: "#ffffff"),
        surfaceHover: Color(hex: "#f1f5f9"),
        border: Color(hex: "#cbd5e1"),
        text: Color(hex: "#0f172a"),
        textMuted: Color(hex: "#475569"),
        sidebarBg: Color(hex: "#f1f5f9"),
        headerBg: Color(hex: "#ffffff"),
        composerBg: Color(hex: "#ffffff"),
        statusNormal: Color(hex: "#4338ca"),
        statusInsert: Color(hex: "#047857"),
        statusTerm: Color(hex: "#b45309"),
        statusVisual: Color(hex: "#7e22ce"),
        statusCommand: Color(hex: "#0369a1"),
        statusOverlay: Color(hex: "#1d4ed8"),
        statusPillText: Color(hex: "#ffffff"),
        flashLabelBg: Color(hex: "#be123c"),
        flashLabelFg: Color(hex: "#ffffff"),
        badgeSuccess: Color(hex: "#166534"),
        badgeWarning: Color(hex: "#92400e"),
        badgeAddition: Color(hex: "#166534"),
        badgeDeletion: Color(hex: "#b91c1c")
    )

    public static let everforest = SkeinPalette(
        id: .everforest,
        isDark: true,
        accent: Color(hex: "#b8d094"),
        accentText: Color.contrastInk(against: "#b8d094"),
        background: Color(hex: "#272e33"),
        surface: Color(hex: "#2e383c"),
        surfaceHover: Color(hex: "#374145"),
        border: Color(hex: "#414b50"),
        text: Color(hex: "#d8ccb2"),
        textMuted: Color(hex: "#a5b3a9"),
        sidebarBg: Color(hex: "#1e2326"),
        headerBg: Color(hex: "#232a2e"),
        composerBg: Color(hex: "#2e383c"),
        statusNormal: Color(hex: "#a7c080"),
        statusInsert: Color(hex: "#83c092"),
        statusTerm: Color(hex: "#dbbc7f"),
        statusVisual: Color(hex: "#d699b6"),
        statusCommand: Color(hex: "#7fbbb3"),
        statusOverlay: Color(hex: "#e69875"),
        statusPillText: Color(hex: "#1e2326"),
        flashLabelBg: Color(hex: "#e69875"),
        flashLabelFg: Color(hex: "#1e2326"),
        badgeSuccess: Color(hex: "#a7c080"),
        badgeWarning: Color(hex: "#dbbc7f"),
        badgeAddition: Color(hex: "#a7c080"),
        badgeDeletion: Color(hex: "#f59698")
    )

    public static let gruvbox = SkeinPalette(
        id: .gruvbox,
        isDark: true,
        accent: Color(hex: "#fabd2f"),
        accentText: Color.contrastInk(against: "#fabd2f"),
        background: Color(hex: "#1d2021"),
        surface: Color(hex: "#282828"),
        surfaceHover: Color(hex: "#32302f"),
        border: Color(hex: "#3c3836"),
        text: Color(hex: "#ebdbb2"),
        textMuted: Color(hex: "#b5a692"),
        sidebarBg: Color(hex: "#181a1b"),
        headerBg: Color(hex: "#202223"),
        composerBg: Color(hex: "#282828"),
        statusNormal: Color(hex: "#d79921"),
        statusInsert: Color(hex: "#b8bb26"),
        statusTerm: Color(hex: "#fe8019"),
        statusVisual: Color(hex: "#d3869b"),
        statusCommand: Color(hex: "#83a598"),
        statusOverlay: Color(hex: "#fabd2f"),
        statusPillText: Color(hex: "#1d2021"),
        flashLabelBg: Color(hex: "#fb4934"),
        flashLabelFg: Color(hex: "#1d2021"),
        badgeSuccess: Color(hex: "#b8bb26"),
        badgeWarning: Color(hex: "#fabd2f"),
        badgeAddition: Color(hex: "#b8bb26"),
        badgeDeletion: Color(hex: "#ff7466")
    )
}

public enum SkeinTypography {
    public static let monoCaption = Font.system(.caption, design: .monospaced)
    public static let monoCaption2 = Font.system(.caption2, design: .monospaced)
    public static let monoFootnote = Font.system(.footnote, design: .monospaced)
    public static let monoSubheadline = Font.system(.subheadline, design: .monospaced)
    public static let monoTitle = Font.system(.title3, design: .monospaced).weight(.semibold)
}

private struct SkeinThemeKey: EnvironmentKey {
    static let defaultValue: SkeinPalette = .t3Dark
}

public extension EnvironmentValues {
    var skeinTheme: SkeinPalette {
        get { self[SkeinThemeKey.self] }
        set { self[SkeinThemeKey.self] = newValue }
    }
}

public struct SkeinCardModifier: ViewModifier {
    @Environment(\.skeinTheme) private var theme
    let background: Color?
    let borderColor: Color?

    public func body(content: Content) -> some View {
        content
            .background(
                RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous)
                    .fill(background ?? theme.surface)
            )
            .overlay(
                RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous)
                    .stroke(borderColor ?? theme.border, lineWidth: theme.borderWidth)
            )
    }
}

public struct SkeinPillModifier: ViewModifier {
    @Environment(\.skeinTheme) private var theme
    let fill: Color
    let stroke: Color

    public func body(content: Content) -> some View {
        content
            .background(
                Capsule(style: .continuous)
                    .fill(fill)
            )
            .overlay(
                Capsule(style: .continuous)
                    .stroke(stroke, lineWidth: theme.borderWidth)
            )
    }
}

public extension View {
    func skeinCard(background: Color? = nil, border: Color? = nil) -> some View {
        modifier(SkeinCardModifier(background: background, borderColor: border))
    }

    func skeinPill(fill: Color, stroke: Color) -> some View {
        modifier(SkeinPillModifier(fill: fill, stroke: stroke))
    }
}

public extension Color {
    init(hex: String) {
        let cleaned = hex.trimmingCharacters(in: CharacterSet.alphanumerics.inverted)
        var int: UInt64 = 0
        Scanner(string: cleaned).scanHexInt64(&int)
        let r, g, b, a: UInt64
        switch cleaned.count {
        case 6:
            (r, g, b, a) = (int >> 16 & 0xFF, int >> 8 & 0xFF, int & 0xFF, 255)
        case 8:
            (r, g, b, a) = (int >> 24 & 0xFF, int >> 16 & 0xFF, int >> 8 & 0xFF, int & 0xFF)
        default:
            (r, g, b, a) = (0, 0, 0, 255)
        }
        self.init(
            .sRGB,
            red: Double(r) / 255.0,
            green: Double(g) / 255.0,
            blue: Double(b) / 255.0,
            opacity: Double(a) / 255.0
        )
    }

    static func contrastInk(against hex: String) -> Color {
        let lumBG = relativeLuminance(hex: hex)
        let lumDark = relativeLuminance(hex: "#0b0d11")
        let lumLight = relativeLuminance(hex: "#ffffff")
        let darkContrast = (max(lumBG, lumDark) + 0.05) / (min(lumBG, lumDark) + 0.05)
        let lightContrast = (max(lumBG, lumLight) + 0.05) / (min(lumBG, lumLight) + 0.05)
        return darkContrast >= lightContrast ? Color(hex: "#0b0d11") : Color(hex: "#ffffff")
    }

    private static func relativeLuminance(hex: String) -> Double {
        let cleaned = hex.trimmingCharacters(in: CharacterSet.alphanumerics.inverted)
        var int: UInt64 = 0
        Scanner(string: cleaned).scanHexInt64(&int)
        let r = Double((int >> 16) & 0xFF) / 255.0
        let g = Double((int >> 8) & 0xFF) / 255.0
        let b = Double(int & 0xFF) / 255.0

        func linearize(_ c: Double) -> Double {
            c <= 0.04045 ? (c / 12.92) : pow((c + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * linearize(r) + 0.7152 * linearize(g) + 0.0722 * linearize(b)
    }
}
