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
    public let surfaceInset: Color
    public let border: Color
    public let borderSubtle: Color
    public let borderControl: Color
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
    public let statusInfo: Color
    public let statusRelay: Color
    public let statusSteer: Color
    public let statusPillText: Color
    public let flashLabelBg: Color
    public let flashLabelFg: Color
    public let badgeSuccess: Color
    public let badgeWarning: Color
    public let badgeAddition: Color
    public let badgeDeletion: Color

    public let cardCornerRadius: CGFloat = 12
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
        surfaceInset: Color(hex: "#0b0d11"),
        border: Color(hex: "#272b36"),
        borderSubtle: Color(hex: "#272b36"),
        borderControl: Color(hex: "#5e6982"),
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
        statusInfo: Color(hex: "#60a5fa"),
        statusRelay: Color(hex: "#22d3ee"),
        statusSteer: Color(hex: "#c084fc"),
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
        surfaceInset: Color(hex: "#f1f5f9"),
        border: Color(hex: "#cbd5e1"),
        borderSubtle: Color(hex: "#cbd5e1"),
        borderControl: Color(hex: "#64748b"),
        text: Color(hex: "#0f172a"),
        textMuted: Color(hex: "#475569"),
        sidebarBg: Color(hex: "#f1f5f9"),
        headerBg: Color(hex: "#ffffff"),
        composerBg: Color(hex: "#ffffff"),
        statusNormal: Color(hex: "#4338ca"),
        statusInsert: Color(hex: "#047857"),
        statusTerm: Color(hex: "#b45309"),
        statusVisual: Color(hex: "#7e22ce"),
        statusCommand: Color(hex: "#075985"),
        statusOverlay: Color(hex: "#1d4ed8"),
        statusInfo: Color(hex: "#1d4ed8"),
        statusRelay: Color(hex: "#075985"),
        statusSteer: Color(hex: "#7e22ce"),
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
        surfaceInset: Color(hex: "#1e2326"),
        border: Color(hex: "#414b50"),
        borderSubtle: Color(hex: "#414b50"),
        borderControl: Color(hex: "#78878b"),
        text: Color(hex: "#d8ccb2"),
        textMuted: Color(hex: "#b3c1b3"),
        sidebarBg: Color(hex: "#1e2326"),
        headerBg: Color(hex: "#232a2e"),
        composerBg: Color(hex: "#2e383c"),
        statusNormal: Color(hex: "#b2ca8b"),
        statusInsert: Color(hex: "#8dcda0"),
        statusTerm: Color(hex: "#dbbc7f"),
        statusVisual: Color(hex: "#e2aac5"),
        statusCommand: Color(hex: "#8cc8c0"),
        statusOverlay: Color(hex: "#e69875"),
        statusInfo: Color(hex: "#8cc8c0"),
        statusRelay: Color(hex: "#8dcda0"),
        statusSteer: Color(hex: "#e2aac5"),
        statusPillText: Color(hex: "#1e2326"),
        flashLabelBg: Color(hex: "#e69875"),
        flashLabelFg: Color(hex: "#1e2326"),
        badgeSuccess: Color(hex: "#b2ca8b"),
        badgeWarning: Color(hex: "#dbbc7f"),
        badgeAddition: Color(hex: "#b2ca8b"),
        badgeDeletion: Color(hex: "#ffa5a7")
    )

    public static let gruvbox = SkeinPalette(
        id: .gruvbox,
        isDark: true,
        accent: Color(hex: "#fabd2f"),
        accentText: Color.contrastInk(against: "#fabd2f"),
        background: Color(hex: "#1d2021"),
        surface: Color(hex: "#282828"),
        surfaceHover: Color(hex: "#32302f"),
        surfaceInset: Color(hex: "#181a1b"),
        border: Color(hex: "#3c3836"),
        borderSubtle: Color(hex: "#3c3836"),
        borderControl: Color(hex: "#7c7066"),
        text: Color(hex: "#ebdbb2"),
        textMuted: Color(hex: "#b5a692"),
        sidebarBg: Color(hex: "#181a1b"),
        headerBg: Color(hex: "#202223"),
        composerBg: Color(hex: "#282828"),
        statusNormal: Color(hex: "#d79921"),
        statusInsert: Color(hex: "#b8bb26"),
        statusTerm: Color(hex: "#fe8019"),
        statusVisual: Color(hex: "#e098ac"),
        statusCommand: Color(hex: "#96b8ab"),
        statusOverlay: Color(hex: "#fabd2f"),
        statusInfo: Color(hex: "#96b8ab"),
        statusRelay: Color(hex: "#8ec9b8"),
        statusSteer: Color(hex: "#e098ac"),
        statusPillText: Color(hex: "#1d2021"),
        flashLabelBg: Color(hex: "#fb4934"),
        flashLabelFg: Color(hex: "#1d2021"),
        badgeSuccess: Color(hex: "#b8bb26"),
        badgeWarning: Color(hex: "#fabd2f"),
        badgeAddition: Color(hex: "#b8bb26"),
        badgeDeletion: Color(hex: "#ff8274")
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

public struct SkeinPrimaryButtonStyle: ButtonStyle {
    @Environment(\.skeinTheme) private var theme
    @Environment(\.isEnabled) private var isEnabled

    let fill: Color
    let foreground: Color
    let minHeight: CGFloat
    let horizontalPadding: CGFloat

    public init(
        fill: Color,
        foreground: Color,
        minHeight: CGFloat = 44,
        horizontalPadding: CGFloat = 14
    ) {
        self.fill = fill
        self.foreground = foreground
        self.minHeight = minHeight
        self.horizontalPadding = horizontalPadding
    }

    public func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .foregroundStyle(isEnabled ? foreground : theme.textMuted)
            .padding(.horizontal, horizontalPadding)
            .frame(minHeight: minHeight)
            .background(
                RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous)
                    .fill(isEnabled ? fill : theme.surfaceHover)
            )
            .opacity(configuration.isPressed ? 0.84 : 1.0)
            .contentShape(RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous))
    }
}

public struct SkeinSecondaryButtonStyle: ButtonStyle {
    @Environment(\.skeinTheme) private var theme
    @Environment(\.isEnabled) private var isEnabled

    let foreground: Color?
    let borderColor: Color?
    let minHeight: CGFloat
    let horizontalPadding: CGFloat

    public init(
        foreground: Color? = nil,
        borderColor: Color? = nil,
        minHeight: CGFloat = 44,
        horizontalPadding: CGFloat = 12
    ) {
        self.foreground = foreground
        self.borderColor = borderColor
        self.minHeight = minHeight
        self.horizontalPadding = horizontalPadding
    }

    public func makeBody(configuration: Configuration) -> some View {
        let activeForeground = foreground ?? theme.text
        let activeBorder = borderColor ?? theme.borderControl
        return configuration.label
            .foregroundStyle(isEnabled ? activeForeground : theme.textMuted)
            .padding(.horizontal, horizontalPadding)
            .frame(minHeight: minHeight)
            .background(
                RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous)
                    .fill(isEnabled ? (configuration.isPressed ? theme.surfaceHover : theme.surface) : theme.surfaceHover)
            )
            .overlay(
                RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous)
                    .stroke(isEnabled ? activeBorder : theme.borderSubtle, lineWidth: theme.borderWidth)
            )
            .contentShape(RoundedRectangle(cornerRadius: theme.cornerRadius, style: .continuous))
    }
}

public struct SkeinCardModifier: ViewModifier {
    @Environment(\.skeinTheme) private var theme
    let background: Color?
    let borderColor: Color?
    let cornerRadius: CGFloat?

    public func body(content: Content) -> some View {
        let radius = cornerRadius ?? theme.cardCornerRadius
        content
            .background(
                RoundedRectangle(cornerRadius: radius, style: .continuous)
                    .fill(background ?? theme.surface)
            )
            .overlay(
                RoundedRectangle(cornerRadius: radius, style: .continuous)
                    .stroke(borderColor ?? theme.borderSubtle, lineWidth: theme.borderWidth)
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
                    .stroke(stroke, lineWidth: 0.5)
            )
    }
}

public extension View {
    func skeinCard(background: Color? = nil, border: Color? = nil, cornerRadius: CGFloat? = nil) -> some View {
        modifier(SkeinCardModifier(background: background, borderColor: border, cornerRadius: cornerRadius))
    }

    func skeinPill(fill: Color, stroke: Color) -> some View {
        modifier(SkeinPillModifier(fill: fill, stroke: stroke))
    }
}

public enum SkeinFormatting {
    /// Groups cryptographic fingerprints into 4-character monospace chunks for visual verification.
    public static func formatFingerprintGrouped(_ raw: String) -> String {
        let trimmed = raw.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "-" }
        let prefix: String
        let body: String
        if let colon = trimmed.firstIndex(of: ":"),
           let offset = Optional(trimmed.distance(from: trimmed.startIndex, to: colon)),
           offset >= 1, offset <= 16 {
            let afterColon = trimmed.index(after: colon)
            prefix = String(trimmed[..<afterColon])
            body = String(trimmed[afterColon...]).replacingOccurrences(of: " ", with: "")
        } else {
            prefix = ""
            body = trimmed.replacingOccurrences(of: " ", with: "")
        }
        guard body.count > 8 else { return trimmed }
        var chunks: [String] = []
        var idx = body.startIndex
        while idx < body.endIndex {
            let next = body.index(idx, offsetBy: 4, limitedBy: body.endIndex) ?? body.endIndex
            chunks.append(String(body[idx..<next]))
            idx = next
        }
        let grouped = chunks.joined(separator: " ")
        return prefix.isEmpty ? grouped : "\(prefix) \(grouped)"
    }

    /// Pure view-layer Markdown stripping for compact session digest previews.
    public static func stripMarkdownForPreview(_ raw: String) -> String {
        let normalized = raw.replacingOccurrences(of: "\r\n", with: "\n")
        let withoutFences = normalized.replacingOccurrences(
            of: "```[A-Za-z0-9_+.-]*",
            with: " ",
            options: .regularExpression
        )
        let cleanedLines = withoutFences
            .components(separatedBy: .newlines)
            .map { line -> String in
                var s = line.trimmingCharacters(in: .whitespaces)
                s = s.replacingOccurrences(of: "^#{1,6}\\s+", with: "", options: .regularExpression)
                s = s.replacingOccurrences(of: "^(?:[-*+]|\\d+\\.)\\s+", with: "", options: .regularExpression)
                s = s.replacingOccurrences(of: "^>+\\s*", with: "", options: .regularExpression)
                return s
            }
            .filter { !$0.isEmpty }
            .joined(separator: " ")

        var result = cleanedLines
        result = result.replacingOccurrences(of: "\\[([^\\]]+)\\]\\([^)]+\\)", with: "$1", options: .regularExpression)
        result = result.replacingOccurrences(of: "`([^`]+)`", with: "$1", options: .regularExpression)
        result = result.replacingOccurrences(of: "\\*\\*(.+?)\\*\\*", with: "$1", options: .regularExpression)
        result = result.replacingOccurrences(of: "__(.+?)__", with: "$1", options: .regularExpression)
        result = result.replacingOccurrences(of: "\\*([^*]+)\\*", with: "$1", options: .regularExpression)
        result = result.replacingOccurrences(of: "\\s+", with: " ", options: .regularExpression)
        return result.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    public static func diffLineColor(for line: String, theme: SkeinPalette) -> Color {
        if line.hasPrefix("+") && !line.hasPrefix("+++") {
            return theme.badgeAddition
        }
        if line.hasPrefix("-") && !line.hasPrefix("---") {
            return theme.badgeDeletion
        }
        if line.hasPrefix("@@") {
            return theme.statusInfo
        }
        return theme.text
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
