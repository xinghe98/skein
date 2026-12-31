import SwiftUI

// MARK: - Brand ID Resolution

public func resolveHarnessBrandId(_ kind: String) -> String {
    let norm = kind.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    switch norm {
    case "codex":
        return "codex"
    case "antigravity", "agy":
        return "antigravity"
    case "opencode":
        return "opencode"
    case "omp", "oh-my-pi", "ohmypi":
        return "omp"
    case "droid", "factory":
        return "droid"
    case "pty", "terminal", "shell":
        return "pty"
    case "skein":
        return "skein"
    case "claude", "anthropic":
        return "claude"
    case "gemini", "google":
        return "gemini"
    case "openai":
        return "openai"
    case "grok", "xai", "x-ai":
        return "grok"
    case "deepseek":
        return "deepseek"
    default:
        let reg = HarnessRegistry.brandId(norm)
        if !reg.isEmpty {
            return reg
        }
        return norm
    }
}

// MARK: - Vector Brand Glyph View (Palette-Only Colors)

public struct BrandLogoView: View {
    @Environment(\.skeinPalette) private var palette

    public let brandId: String
    public let size: CGFloat

    public init(brandId: String, size: CGFloat = 18) {
        self.brandId = brandId
        self.size = size
    }

    private var resolvedId: String {
        resolveHarnessBrandId(brandId)
    }

    public var body: some View {
        Canvas { context, canvasSize in
            let w = canvasSize.width
            let h = canvasSize.height
            let d = min(w, h)
            guard d > 2 else { return }
            let ox = (w - d) * 0.5
            let oy = (h - d) * 0.5
            let cx = w * 0.5
            let cy = h * 0.5
            let strokeWidth = max(1.1, d * 0.11)

            switch resolvedId {
            case "codex":
                drawBlossom(context: &context, ox: ox, oy: oy, d: d, color: palette.text)

            case "openai":
                drawBlossom(context: &context, ox: ox, oy: oy, d: d, color: palette.badgeSuccess)

            case "omp":
                var ctx = context
                ctx.translateBy(x: ox, y: oy)
                let s = d / 64.0
                ctx.scaleBy(x: s, y: s)
                let path = BrandSVGPaths.ompPi
                let gradient = Gradient(colors: [palette.statusSteer, palette.accent, palette.statusRelay])
                ctx.fill(
                    path,
                    with: .linearGradient(gradient, startPoint: CGPoint(x: 10, y: 14), endPoint: CGPoint(x: 54, y: 56)),
                    style: FillStyle(eoFill: false)
                )

            case "opencode":
                var ctx = context
                ctx.translateBy(x: ox, y: oy)
                let s = d / 512.0
                ctx.scaleBy(x: s, y: s)
                let innerRect = Path(CGRect(x: 192, y: 224, width: 128, height: 128))
                ctx.fill(innerRect, with: .color(palette.text.opacity(0.28)))
                ctx.fill(BrandSVGPaths.openCodeFrame, with: .color(palette.text), style: FillStyle(eoFill: true))

            case "antigravity":
                var ctx = context
                ctx.translateBy(x: ox, y: oy)
                let s = d / 24.0
                ctx.scaleBy(x: s, y: s)
                ctx.clip(to: BrandSVGPaths.antigravityArch)
                let bounds = CGRect(x: -2, y: -2, width: 28, height: 28)
                ctx.fill(Path(bounds), with: .color(palette.statusInfo))
                ctx.fill(
                    Path(bounds),
                    with: .radialGradient(
                        Gradient(colors: [palette.badgeSuccess, palette.badgeSuccess.opacity(0.75), palette.badgeSuccess.opacity(0)]),
                        center: CGPoint(x: 4.8, y: 8.2),
                        startRadius: 0,
                        endRadius: 10.4
                    )
                )
                ctx.fill(
                    Path(bounds),
                    with: .radialGradient(
                        Gradient(colors: [palette.badgeDeletion, palette.badgeDeletion.opacity(0.78), palette.badgeDeletion.opacity(0)]),
                        center: CGPoint(x: 17.6, y: 5.0),
                        startRadius: 0,
                        endRadius: 8.6
                    )
                )
                ctx.fill(
                    Path(bounds),
                    with: .radialGradient(
                        Gradient(colors: [palette.badgeWarning, palette.badgeWarning.opacity(0.85), palette.badgeWarning.opacity(0)]),
                        center: CGPoint(x: 11.2, y: 1.8),
                        startRadius: 0,
                        endRadius: 7.8
                    )
                )

            case "droid":
                var ctx = context
                ctx.translateBy(x: ox, y: oy)
                let s = d / 24.0
                ctx.scaleBy(x: s, y: s)
                let grad = Gradient(colors: [palette.effortHigh, palette.effortMax])
                let shading = GraphicsContext.Shading.linearGradient(
                    grad,
                    startPoint: CGPoint(x: 2.5, y: 2.5),
                    endPoint: CGPoint(x: 21.5, y: 21.5)
                )
                ctx.fill(BrandSVGPaths.droidFrame, with: shading, style: FillStyle(eoFill: true))
                ctx.fill(BrandSVGPaths.droidCore, with: shading, style: FillStyle(eoFill: false))

            case "pty":
                let rect = CGRect(x: ox + d * 0.08, y: oy + d * 0.14, width: d * 0.84, height: d * 0.72)
                let box = Path(roundedRect: rect, cornerRadius: d * 0.16)
                context.stroke(box, with: .color(palette.textMuted), lineWidth: strokeWidth * 0.85)
                var chevron = Path()
                chevron.move(to: CGPoint(x: ox + d * 0.28, y: oy + d * 0.36))
                chevron.addLine(to: CGPoint(x: ox + d * 0.45, y: oy + d * 0.50))
                chevron.addLine(to: CGPoint(x: ox + d * 0.28, y: oy + d * 0.64))
                context.stroke(
                    chevron,
                    with: .color(palette.text),
                    style: StrokeStyle(lineWidth: strokeWidth, lineCap: .round, lineJoin: .round)
                )
                var underscore = Path()
                underscore.move(to: CGPoint(x: ox + d * 0.53, y: oy + d * 0.63))
                underscore.addLine(to: CGPoint(x: ox + d * 0.72, y: oy + d * 0.63))
                context.stroke(
                    underscore,
                    with: .color(palette.accent),
                    style: StrokeStyle(lineWidth: strokeWidth, lineCap: .round)
                )

            case "skein":
                var loopA = Path()
                loopA.addEllipse(in: CGRect(x: cx - d * 0.34, y: cy - d * 0.24, width: d * 0.48, height: d * 0.48))
                var loopB = Path()
                loopB.addEllipse(in: CGRect(x: cx - d * 0.14, y: cy - d * 0.24, width: d * 0.48, height: d * 0.48))
                context.stroke(loopA, with: .color(palette.accent), lineWidth: strokeWidth * 1.05)
                context.stroke(loopB, with: .color(palette.text), lineWidth: strokeWidth * 1.05)
                let centerDot = Path(ellipseIn: CGRect(x: cx - d * 0.06, y: cy - d * 0.06, width: d * 0.12, height: d * 0.12))
                context.fill(centerDot, with: .color(palette.accent))

            case "claude":
                let rOuter = d * 0.43
                let rInner = d * 0.10
                for i in 0..<8 {
                    let angle = (Double(i) * 45.0 - 90.0) * .pi / 180.0
                    let len = (i % 2 == 0) ? rOuter : rOuter * 0.76
                    var ray = Path()
                    ray.move(to: CGPoint(x: cx + rInner * CGFloat(cos(angle)), y: cy + rInner * CGFloat(sin(angle))))
                    ray.addLine(to: CGPoint(x: cx + len * CGFloat(cos(angle)), y: cy + len * CGFloat(sin(angle))))
                    context.stroke(
                        ray,
                        with: .color(palette.effortMax),
                        style: StrokeStyle(lineWidth: strokeWidth * 1.1, lineCap: .round)
                    )
                }

            case "gemini":
                var star = Path()
                let outer = d * 0.44
                let ctrl = d * 0.11
                star.move(to: CGPoint(x: cx, y: cy - outer))
                star.addQuadCurve(to: CGPoint(x: cx + outer, y: cy), control: CGPoint(x: cx + ctrl, y: cy - ctrl))
                star.addQuadCurve(to: CGPoint(x: cx, y: cy + outer), control: CGPoint(x: cx + ctrl, y: cy + ctrl))
                star.addQuadCurve(to: CGPoint(x: cx - outer, y: cy), control: CGPoint(x: cx - ctrl, y: cy + ctrl))
                star.addQuadCurve(to: CGPoint(x: cx, y: cy - outer), control: CGPoint(x: cx - ctrl, y: cy - ctrl))
                star.closeSubpath()
                let grad = Gradient(colors: [palette.statusInfo, palette.statusSteer])
                context.fill(
                    star,
                    with: .linearGradient(grad, startPoint: CGPoint(x: ox, y: oy), endPoint: CGPoint(x: ox + d, y: oy + d))
                )

            case "grok":
                var slash = Path()
                slash.move(to: CGPoint(x: ox + d * 0.22, y: oy + d * 0.80))
                slash.addLine(to: CGPoint(x: ox + d * 0.78, y: oy + d * 0.20))
                var armA = Path()
                armA.move(to: CGPoint(x: ox + d * 0.24, y: oy + d * 0.22))
                armA.addLine(to: CGPoint(x: ox + d * 0.46, y: oy + d * 0.46))
                var armB = Path()
                armB.move(to: CGPoint(x: ox + d * 0.56, y: oy + d * 0.56))
                armB.addLine(to: CGPoint(x: ox + d * 0.78, y: oy + d * 0.80))
                let style = StrokeStyle(lineWidth: strokeWidth * 1.25, lineCap: .round)
                context.stroke(slash, with: .color(palette.text), style: style)
                context.stroke(armA, with: .color(palette.text), style: style)
                context.stroke(armB, with: .color(palette.text), style: style)

            case "deepseek":
                var body = Path()
                body.move(to: CGPoint(x: ox + d * 0.16, y: oy + d * 0.54))
                body.addCurve(
                    to: CGPoint(x: ox + d * 0.74, y: oy + d * 0.48),
                    control1: CGPoint(x: ox + d * 0.22, y: oy + d * 0.24),
                    control2: CGPoint(x: ox + d * 0.62, y: oy + d * 0.22)
                )
                body.addLine(to: CGPoint(x: ox + d * 0.88, y: oy + d * 0.34))
                body.addLine(to: CGPoint(x: ox + d * 0.84, y: oy + d * 0.58))
                body.addCurve(
                    to: CGPoint(x: ox + d * 0.16, y: oy + d * 0.54),
                    control1: CGPoint(x: ox + d * 0.68, y: oy + d * 0.82),
                    control2: CGPoint(x: ox + d * 0.24, y: oy + d * 0.80)
                )
                body.closeSubpath()
                context.fill(body, with: .color(palette.statusInfo))
                let eye = Path(ellipseIn: CGRect(x: ox + d * 0.30, y: oy + d * 0.42, width: d * 0.13, height: d * 0.13))
                context.fill(eye, with: .color(palette.accentText))

            default:
                var diamond = Path()
                diamond.move(to: CGPoint(x: cx, y: oy + d * 0.14))
                diamond.addLine(to: CGPoint(x: ox + d * 0.86, y: cy))
                diamond.addLine(to: CGPoint(x: cx, y: oy + d * 0.86))
                diamond.addLine(to: CGPoint(x: ox + d * 0.14, y: cy))
                diamond.closeSubpath()
                context.stroke(
                    diamond,
                    with: .color(palette.textMuted),
                    style: StrokeStyle(lineWidth: strokeWidth, lineJoin: .round)
                )
                let dot = Path(ellipseIn: CGRect(x: cx - d * 0.10, y: cy - d * 0.10, width: d * 0.20, height: d * 0.20))
                context.fill(dot, with: .color(palette.textMuted))
            }
        }
        .frame(width: size, height: size)
        .accessibilityHidden(true)
    }

    private func drawBlossom(context: inout GraphicsContext, ox: CGFloat, oy: CGFloat, d: CGFloat, color: Color) {
        var ctx = context
        ctx.translateBy(x: ox, y: oy)
        let s = d / 24.0
        ctx.scaleBy(x: s, y: s)
        ctx.fill(BrandSVGPaths.openAiBlossom, with: .color(color), style: FillStyle(eoFill: true))
    }
}

// MARK: - Ported Vector Paths (from BrandIcons.kt)

private enum BrandSVGPaths {
    static let ompPi: Path = {
        var p = Path()
        p.move(to: CGPoint(x: 10, y: 14))
        p.addLine(to: CGPoint(x: 54, y: 14))
        p.addLine(to: CGPoint(x: 54, y: 23))
        p.addLine(to: CGPoint(x: 43, y: 23))
        p.addLine(to: CGPoint(x: 43, y: 56))
        p.addLine(to: CGPoint(x: 34, y: 56))
        p.addLine(to: CGPoint(x: 34, y: 23))
        p.addLine(to: CGPoint(x: 25, y: 23))
        p.addLine(to: CGPoint(x: 25, y: 45))
        p.addLine(to: CGPoint(x: 16, y: 45))
        p.addLine(to: CGPoint(x: 16, y: 23))
        p.addLine(to: CGPoint(x: 10, y: 23))
        p.closeSubpath()
        return p
    }()

    static let openCodeFrame: Path = {
        var p = Path()
        p.addRect(CGRect(x: 128, y: 96, width: 256, height: 320))
        p.addRect(CGRect(x: 192, y: 160, width: 128, height: 192))
        return p
    }()

    static let antigravityArch: Path = {
        var p = Path()
        p.move(to: CGPoint(x: 21.751, y: 22.607))
        p.addCurve(
            to: CGPoint(x: 23.259, y: 21.099),
            control1: CGPoint(x: 23.091, y: 23.612),
            control2: CGPoint(x: 25.101, y: 22.942)
        )
        p.addCurve(
            to: CGPoint(x: 12.037, y: 1),
            control1: CGPoint(x: 17.73, y: 15.74),
            control2: CGPoint(x: 18.904, y: 1)
        )
        p.addCurve(
            to: CGPoint(x: 0.815, y: 21.1),
            control1: CGPoint(x: 5.17, y: 1),
            control2: CGPoint(x: 6.342, y: 15.74)
        )
        p.addCurve(
            to: CGPoint(x: 2.322, y: 22.606),
            control1: CGPoint(x: -1.195, y: 23.109),
            control2: CGPoint(x: 0.982, y: 23.611)
        )
        p.addCurve(
            to: CGPoint(x: 12.037, y: 12.892),
            control1: CGPoint(x: 7.514, y: 19.089),
            control2: CGPoint(x: 7.179, y: 12.892)
        )
        p.addCurve(
            to: CGPoint(x: 21.751, y: 22.607),
            control1: CGPoint(x: 16.894, y: 12.892),
            control2: CGPoint(x: 16.559, y: 19.089)
        )
        p.closeSubpath()
        return p
    }()

    static let droidFrame: Path = {
        var p = Path()
        p.move(to: CGPoint(x: 7.5, y: 2.5))
        p.addLine(to: CGPoint(x: 16.5, y: 2.5))
        p.addLine(to: CGPoint(x: 21.5, y: 7.5))
        p.addLine(to: CGPoint(x: 21.5, y: 16.5))
        p.addLine(to: CGPoint(x: 16.5, y: 21.5))
        p.addLine(to: CGPoint(x: 7.5, y: 21.5))
        p.addLine(to: CGPoint(x: 2.5, y: 16.5))
        p.addLine(to: CGPoint(x: 2.5, y: 7.5))
        p.closeSubpath()
        p.move(to: CGPoint(x: 9.2, y: 6.5))
        p.addLine(to: CGPoint(x: 6.5, y: 9.2))
        p.addLine(to: CGPoint(x: 6.5, y: 14.8))
        p.addLine(to: CGPoint(x: 9.2, y: 17.5))
        p.addLine(to: CGPoint(x: 14.8, y: 17.5))
        p.addLine(to: CGPoint(x: 17.5, y: 14.8))
        p.addLine(to: CGPoint(x: 17.5, y: 9.2))
        p.addLine(to: CGPoint(x: 14.8, y: 6.5))
        p.closeSubpath()
        return p
    }()

    static let droidCore: Path = {
        Path(CGRect(x: 9.5, y: 10, width: 5.0, height: 4.0))
    }()

    static let openAiBlossom: Path = {
        let raw =
            "M9.205 8.658v-2.26c0-.19.072-.333.238-.428l4.543-2.616c.619-.357 1.356-.523 2.117-.523 2.854 0 4.662 2.212 4.662 4.566 0 .167 0 .357-.024.547l-4.71-2.759a.797.797 0 00-.856 0l-5.97 3.473z" +
            "m10.609 8.8V12.06c0-.333-.143-.57-.429-.737l-5.97-3.473 1.95-1.118a.433.433 0 01.476 0l4.543 2.617c1.309.76 2.189 2.378 2.189 3.948 0 1.808-1.07 3.473-2.76 4.163z" +
            "M7.802 12.703l-1.95-1.142c-.167-.095-.239-.238-.239-.428V5.899c0-2.545 1.95-4.472 4.591-4.472 1 0 1.927.333 2.712.928L8.23 5.067c-.285.166-.428.404-.428.737v6.898z" +
            "M12 15.128l-2.795-1.57v-3.33L12 8.658l2.795 1.57v3.33L12 15.128z" +
            "m1.796 7.23c-1 0-1.927-.332-2.712-.927l4.686-2.712c.285-.166.428-.404.428-.737v-6.898l1.974 1.142c.167.095.238.238.238.428v5.233c0 2.545-1.974 4.472-4.614 4.472z" +
            "m-5.637-5.303l-4.544-2.617c-1.308-.761-2.188-2.378-2.188-3.948A4.482 4.482 0 014.21 6.327v5.423c0 .333.143.571.428.738l5.947 3.449-1.95 1.118a.432.432 0 01-.476 0z" +
            "m-.262 3.9c-2.688 0-4.662-2.021-4.662-4.519 0-.19.024-.38.047-.57l4.686 2.71c.286.167.571.167.856 0l5.97-3.448v2.26c0 .19-.07.333-.237.428l-4.543 2.616c-.619.357-1.356.523-2.117.523z" +
            "m5.899 2.83a5.947 5.947 0 005.827-4.756C22.287 18.339 24 15.84 24 13.296c0-1.665-.713-3.282-1.998-4.448.119-.5.19-.999.19-1.498 0-3.401-2.759-5.947-5.946-5.947-.642 0-1.26.095-1.88.31A5.962 5.962 0 0010.205 0a5.947 5.947 0 00-5.827 4.757C1.713 5.447 0 7.945 0 10.49c0 1.666.713 3.283 1.998 4.448-.119.5-.19 1-.19 1.499 0 3.401 2.759 5.946 5.946 5.946.642 0 1.26-.095 1.88-.309a5.96 5.96 0 004.162 1.713z"
        return parseMiniSVGPath(raw)
    }()

    private static func parseMiniSVGPath(_ d: String) -> Path {
        let chars = Array(d.unicodeScalars)
        var i = 0
        var path = Path()
        var current = CGPoint.zero
        var start = CGPoint.zero
        var cmd: UnicodeScalar = " "

        func skipSep() {
            while i < chars.count && (chars[i] == " " || chars[i] == "," || chars[i] == "\n" || chars[i] == "\t") {
                i += 1
            }
        }

        func isCmd(_ s: UnicodeScalar) -> Bool {
            ("a"..."z").contains(s) || ("A"..."Z").contains(s)
        }

        func readDouble() -> Double? {
            skipSep()
            guard i < chars.count else { return nil }
            let begin = i
            if chars[i] == "+" || chars[i] == "-" { i += 1 }
            var hasDigit = false
            while i < chars.count && ("0"..."9").contains(chars[i]) {
                hasDigit = true
                i += 1
            }
            if i < chars.count && chars[i] == "." {
                i += 1
                while i < chars.count && ("0"..."9").contains(chars[i]) {
                    hasDigit = true
                    i += 1
                }
            }
            if !hasDigit {
                i = begin
                return nil
            }
            if i < chars.count && (chars[i] == "e" || chars[i] == "E") {
                let expBegin = i
                i += 1
                if i < chars.count && (chars[i] == "+" || chars[i] == "-") { i += 1 }
                var expDigits = false
                while i < chars.count && ("0"..."9").contains(chars[i]) {
                    expDigits = true
                    i += 1
                }
                if !expDigits { i = expBegin }
            }
            let str = String(String.UnicodeScalarView(chars[begin..<i]))
            return Double(str)
        }

        func readFlag() -> Double? {
            skipSep()
            guard i < chars.count, chars[i] == "0" || chars[i] == "1" else { return nil }
            let v: Double = chars[i] == "1" ? 1.0 : 0.0
            i += 1
            return v
        }

        func hasNextNum() -> Bool {
            skipSep()
            guard i < chars.count else { return false }
            let s = chars[i]
            return ("0"..."9").contains(s) || s == "." || s == "+" || s == "-"
        }

        while i < chars.count {
            skipSep()
            guard i < chars.count else { break }
            if isCmd(chars[i]) {
                cmd = chars[i]
                i += 1
            }
            switch cmd {
            case "M", "m":
                let isRel = cmd == "m"
                var first = true
                while hasNextNum() {
                    guard let x = readDouble(), let y = readDouble() else { break }
                    let pt = isRel ? CGPoint(x: current.x + x, y: current.y + y) : CGPoint(x: x, y: y)
                    if first {
                        path.move(to: pt)
                        start = pt
                        first = false
                    } else {
                        path.addLine(to: pt)
                    }
                    current = pt
                }
                cmd = isRel ? "l" : "L"
            case "L", "l":
                let isRel = cmd == "l"
                while hasNextNum() {
                    guard let x = readDouble(), let y = readDouble() else { break }
                    let pt = isRel ? CGPoint(x: current.x + x, y: current.y + y) : CGPoint(x: x, y: y)
                    path.addLine(to: pt)
                    current = pt
                }
            case "H", "h":
                let isRel = cmd == "h"
                while hasNextNum() {
                    guard let x = readDouble() else { break }
                    let pt = CGPoint(x: isRel ? current.x + x : x, y: current.y)
                    path.addLine(to: pt)
                    current = pt
                }
            case "V", "v":
                let isRel = cmd == "v"
                while hasNextNum() {
                    guard let y = readDouble() else { break }
                    let pt = CGPoint(x: current.x, y: isRel ? current.y + y : y)
                    path.addLine(to: pt)
                    current = pt
                }
            case "C", "c":
                let isRel = cmd == "c"
                while hasNextNum() {
                    guard let x1 = readDouble(), let y1 = readDouble(),
                          let x2 = readDouble(), let y2 = readDouble(),
                          let x = readDouble(), let y = readDouble() else { break }
                    let c1 = isRel ? CGPoint(x: current.x + x1, y: current.y + y1) : CGPoint(x: x1, y: y1)
                    let c2 = isRel ? CGPoint(x: current.x + x2, y: current.y + y2) : CGPoint(x: x2, y: y2)
                    let end = isRel ? CGPoint(x: current.x + x, y: current.y + y) : CGPoint(x: x, y: y)
                    path.addCurve(to: end, control1: c1, control2: c2)
                    current = end
                }
            case "A", "a":
                let isRel = cmd == "a"
                while hasNextNum() {
                    guard let rxRaw = readDouble(), let ryRaw = readDouble(),
                          let xRotDeg = readDouble(),
                          let largeArcFlag = readFlag(), let sweepFlag = readFlag(),
                          let x = readDouble(), let y = readDouble() else { break }
                    let end = isRel ? CGPoint(x: current.x + x, y: current.y + y) : CGPoint(x: x, y: y)
                    appendArc(
                        to: &path,
                        from: current,
                        to: end,
                        rx: abs(rxRaw),
                        ry: abs(ryRaw),
                        xAxisRotationDeg: xRotDeg,
                        largeArc: largeArcFlag > 0.5,
                        sweep: sweepFlag > 0.5
                    )
                    current = end
                }
            case "Z", "z":
                path.closeSubpath()
                current = start
            default:
                i += 1
            }
        }
        return path
    }

    private static func appendArc(
        to path: inout Path,
        from p1: CGPoint,
        to p2: CGPoint,
        rx rxIn: Double,
        ry ryIn: Double,
        xAxisRotationDeg: Double,
        largeArc: Bool,
        sweep: Bool
    ) {
        if p1 == p2 { return }
        if rxIn == 0 || ryIn == 0 {
            path.addLine(to: p2)
            return
        }
        var rx = rxIn
        var ry = ryIn
        let phi = xAxisRotationDeg * .pi / 180.0
        let cosPhi = cos(phi)
        let sinPhi = sin(phi)

        let dx2 = Double(p1.x - p2.x) * 0.5
        let dy2 = Double(p1.y - p2.y) * 0.5
        let x1p = cosPhi * dx2 + sinPhi * dy2
        let y1p = -sinPhi * dx2 + cosPhi * dy2

        let lambda = (x1p * x1p) / (rx * rx) + (y1p * y1p) / (ry * ry)
        if lambda > 1.0 {
            let scale = sqrt(lambda)
            rx *= scale
            ry *= scale
        }

        let rxSq = rx * rx
        let rySq = ry * ry
        let x1pSq = x1p * x1p
        let y1pSq = y1p * y1p
        let num = max(0.0, rxSq * rySq - rxSq * y1pSq - rySq * x1pSq)
        let den = max(1e-12, rxSq * y1pSq + rySq * x1pSq)
        let sign: Double = (largeArc == sweep) ? -1.0 : 1.0
        let coef = sign * sqrt(num / den)

        let cxp = coef * (rx * y1p / ry)
        let cyp = coef * (-ry * x1p / rx)
        let cx = cosPhi * cxp - sinPhi * cyp + Double(p1.x + p2.x) * 0.5
        let cy = sinPhi * cxp + cosPhi * cyp + Double(p1.y + p2.y) * 0.5

        func vecAngle(_ ux: Double, _ uy: Double, _ vx: Double, _ vy: Double) -> Double {
            let dot = ux * vx + uy * vy
            let len = max(1e-12, sqrt(ux * ux + uy * uy) * sqrt(vx * vx + vy * vy))
            let c = min(1.0, max(-1.0, dot / len))
            let ang = acos(c)
            return (ux * vy - uy * vx) < 0 ? -ang : ang
        }

        let startAngle = vecAngle(1, 0, (x1p - cxp) / rx, (y1p - cyp) / ry)
        var deltaAngle = vecAngle(
            (x1p - cxp) / rx, (y1p - cyp) / ry,
            (-x1p - cxp) / rx, (-y1p - cyp) / ry
        )
        if !sweep && deltaAngle > 0 { deltaAngle -= 2.0 * .pi }
        if sweep && deltaAngle < 0 { deltaAngle += 2.0 * .pi }

        let segments = max(1, Int(ceil(abs(deltaAngle) / (.pi / 2.0))))
        let segAngle = deltaAngle / Double(segments)
        let alpha = (4.0 / 3.0) * tan(segAngle / 4.0)

        var angle = startAngle
        var curr = p1
        for _ in 0..<segments {
            let nextAngle = angle + segAngle
            let ca = cos(angle), sa = sin(angle)
            let cb = cos(nextAngle), sb = sin(nextAngle)

            let e1x = rx * ca, e1y = ry * sa
            let e2x = rx * cb, e2y = ry * sb

            let d1x = -rx * sa, d1y = ry * ca
            let d2x = -rx * sb, d2y = ry * cb

            func mapPt(_ px: Double, _ py: Double) -> CGPoint {
                CGPoint(x: cosPhi * px - sinPhi * py + cx, y: sinPhi * px + cosPhi * py + cy)
            }

            let c1 = mapPt(e1x + alpha * d1x, e1y + alpha * d1y)
            let c2 = mapPt(e2x - alpha * d2x, e2y - alpha * d2y)
            let end = mapPt(e2x, e2y)
            path.addCurve(to: end, control1: c1, control2: c2)
            curr = end
            angle = nextAngle
        }
        _ = curr
    }
}
