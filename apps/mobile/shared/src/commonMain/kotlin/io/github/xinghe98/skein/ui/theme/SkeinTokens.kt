package io.github.xinghe98.skein.ui.theme

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.colorspace.ColorSpaces
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import kotlin.math.PI
import kotlin.math.cbrt
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow
import kotlin.math.roundToInt
import kotlin.math.sin

// Spacing scale constants derived from single-source design/tokens.json (SkeinTokensGen.kt).
val SpaceHair: Dp = SkeinGeneratedTokens.SpaceHair
val Space1: Dp = SkeinGeneratedTokens.Space1
val SpaceTight: Dp = SkeinGeneratedTokens.SpaceTight
val Space2: Dp = SkeinGeneratedTokens.Space2
val SpaceSnug: Dp = SkeinGeneratedTokens.SpaceSnug
val Space3: Dp = SkeinGeneratedTokens.Space3
val Space4: Dp = SkeinGeneratedTokens.Space4
val Space5: Dp = SkeinGeneratedTokens.Space5
val Space6: Dp = SkeinGeneratedTokens.Space6

// Radius scale constants derived from single-source design/tokens.json.
val RadiusSM: Dp = SkeinGeneratedTokens.RadiusSM
val RadiusMD: Dp = SkeinGeneratedTokens.RadiusMD
val RadiusLG: Dp = SkeinGeneratedTokens.RadiusLG
val RadiusXL: Dp = SkeinGeneratedTokens.RadiusXL
val RadiusCard: Dp = SkeinGeneratedTokens.RadiusCard
val RadiusComposer: Dp = SkeinGeneratedTokens.RadiusComposer
val RadiusPill: Dp = SkeinGeneratedTokens.RadiusPill

// Layout geometry constants derived from single-source design/tokens.json.
val ProseMaxWidth: Dp = SkeinGeneratedTokens.ProseMaxWidth
val ComposerMaxWidth: Dp = SkeinGeneratedTokens.ComposerMaxWidth
val MobileComposerPillHeight: Dp = SkeinGeneratedTokens.MobileComposerPillHeight

// Optical irradiation compensation weights derived from single-source design/tokens.json.
const val GlyphStrokeDark: Float = SkeinGeneratedTokens.GlyphStrokeDark
const val GlyphStrokeLight: Float = SkeinGeneratedTokens.GlyphStrokeLight

// ISO/IEC 18004 high-contrast QR code constants derived from single-source design/tokens.json.
val QrForeground: Color = SkeinGeneratedTokens.QrForeground
val QrBackground: Color = SkeinGeneratedTokens.QrBackground
const val QrQuietZoneModules: Int = SkeinGeneratedTokens.QrQuietZoneModules

// WCAG & sidebar ramp calibration constants.
const val WcagAaMinContrast: Double = SkeinGeneratedTokens.WcagAaMinContrast
const val WcagNonTextMinContrast: Double = 3.0
const val SidebarHoverContrastTarget: Double = 1.095
const val SidebarSelectedContrastTarget: Double = 1.190
const val IdentityPaletteSize: Int = 6

private const val OpticalMutedAlphaDark: Float = SkeinGeneratedTokens.OpticalMutedAlphaDark
private const val OpticalMutedAlphaLight: Float = SkeinGeneratedTokens.OpticalMutedAlphaLight
private const val ControlTrayStepInsetDp: Float = SkeinGeneratedTokens.ControlTrayStepInsetDp
private const val ControlTrayMinWidthDp: Float = SkeinGeneratedTokens.ControlTrayMinWidthDp

// Neutral contrast inks share desktop's sources (buttons.dark_primary_text / light_primary_text).
private val DeepInk: Color = SkeinGeneratedTokens.PrimaryBtnDarkText
private val PureWhite: Color = SkeinGeneratedTokens.PrimaryBtnLightText
private val IdentityHues: List<Float> = listOf(20f, 75f, 145f, 195f, 255f, 310f)

/**
 * Namespace alias exposing all design-system spacing, radius, QR, geometry, and
 * Oklab optical color-engineering helpers for both qualified and top-level callers.
 */
object SkeinTokens {
    val SpaceHair: Dp = io.github.xinghe98.skein.ui.theme.SpaceHair
    val Space1: Dp = io.github.xinghe98.skein.ui.theme.Space1
    val SpaceTight: Dp = io.github.xinghe98.skein.ui.theme.SpaceTight
    val Space2: Dp = io.github.xinghe98.skein.ui.theme.Space2
    val SpaceSnug: Dp = io.github.xinghe98.skein.ui.theme.SpaceSnug
    val Space3: Dp = io.github.xinghe98.skein.ui.theme.Space3
    val Space4: Dp = io.github.xinghe98.skein.ui.theme.Space4
    val Space5: Dp = io.github.xinghe98.skein.ui.theme.Space5
    val Space6: Dp = io.github.xinghe98.skein.ui.theme.Space6

    val RadiusSM: Dp = io.github.xinghe98.skein.ui.theme.RadiusSM
    val RadiusMD: Dp = io.github.xinghe98.skein.ui.theme.RadiusMD
    val RadiusLG: Dp = io.github.xinghe98.skein.ui.theme.RadiusLG
    val RadiusXL: Dp = io.github.xinghe98.skein.ui.theme.RadiusXL
    val RadiusCard: Dp = io.github.xinghe98.skein.ui.theme.RadiusCard
    val RadiusComposer: Dp = io.github.xinghe98.skein.ui.theme.RadiusComposer
    val RadiusPill: Dp = io.github.xinghe98.skein.ui.theme.RadiusPill

    val ProseMaxWidth: Dp = io.github.xinghe98.skein.ui.theme.ProseMaxWidth
    val ComposerMaxWidth: Dp = io.github.xinghe98.skein.ui.theme.ComposerMaxWidth
    val MobileComposerPillHeight: Dp = io.github.xinghe98.skein.ui.theme.MobileComposerPillHeight

    const val GlyphStrokeDark: Float = io.github.xinghe98.skein.ui.theme.GlyphStrokeDark
    const val GlyphStrokeLight: Float = io.github.xinghe98.skein.ui.theme.GlyphStrokeLight

    val QrForeground: Color = io.github.xinghe98.skein.ui.theme.QrForeground
    val QrBackground: Color = io.github.xinghe98.skein.ui.theme.QrBackground
    const val QrQuietZoneModules: Int = io.github.xinghe98.skein.ui.theme.QrQuietZoneModules

    fun nestedRadius(outer: Dp, inset: Dp): Dp =
        io.github.xinghe98.skein.ui.theme.nestedRadius(outer, inset)

    fun evenInset(pad: Dp): PaddingValues =
        io.github.xinghe98.skein.ui.theme.evenInset(pad)

    fun controlTrayWidth(composerMaxW: Dp, step: Int): Dp =
        io.github.xinghe98.skein.ui.theme.controlTrayWidth(composerMaxW, step)

    fun glyphStrokeWeight(dark: Boolean): Float =
        io.github.xinghe98.skein.ui.theme.glyphStrokeWeight(dark)

    fun borderEmphasisWidth(dark: Boolean, active: Boolean): Dp =
        io.github.xinghe98.skein.ui.theme.borderEmphasisWidth(dark, active)

    fun blendOver(fg: Color, bg: Color): Color =
        io.github.xinghe98.skein.ui.theme.blendOver(fg, bg)

    fun relativeLuminance(color: Color): Double =
        io.github.xinghe98.skein.ui.theme.relativeLuminance(color)

    fun contrastRatio(fg: Color, bg: Color): Double =
        io.github.xinghe98.skein.ui.theme.contrastRatio(fg, bg)

    fun contrastInk(bg: Color): Color =
        io.github.xinghe98.skein.ui.theme.contrastInk(bg)

    fun mixOklab(a: Color, b: Color, t: Float): Color =
        io.github.xinghe98.skein.ui.theme.mixOklab(a, b, t)

    fun oklchColor(lightness: Float, chroma: Float, hueDegrees: Float, alpha: Float = 1f): Color =
        io.github.xinghe98.skein.ui.theme.oklchColor(lightness, chroma, hueDegrees, alpha)

    fun deriveOpticalTextMuted(primary: Color, surface: Color, dark: Boolean): Color =
        io.github.xinghe98.skein.ui.theme.deriveOpticalTextMuted(primary, surface, dark)

    fun ensureContrast(fg: Color, bg: Color, minRatio: Double): Color =
        io.github.xinghe98.skein.ui.theme.ensureContrast(fg, bg, minRatio)

    fun peerRelayStitchColor(kindFg: Color, colors: SkeinColors): Color =
        io.github.xinghe98.skein.ui.theme.peerRelayStitchColor(kindFg, colors)

    fun ensureContrastOnSurfaces(
        fg: Color,
        surfaces: List<Color>,
        dark: Boolean,
        minRatio: Double = WcagAaMinContrast,
        checkPill: Boolean = false,
    ): Color = io.github.xinghe98.skein.ui.theme.ensureContrastOnSurfaces(fg, surfaces, dark, minRatio, checkPill)

    fun deriveSidebarRowState(surface: Color, text: Color): Pair<Color, Color> =
        io.github.xinghe98.skein.ui.theme.deriveSidebarRowState(surface, text)

    fun deriveIdentityPalette(dark: Boolean, surfaces: List<Color>): List<Color> =
        io.github.xinghe98.skein.ui.theme.deriveIdentityPalette(dark, surfaces)
}

fun nestedRadius(outer: Dp, inset: Dp): Dp {
    val o = outer.value
    if (o.isNaN() || o <= 0f) return 0.dp
    if (outer >= RadiusPill) return RadiusPill
    val ins = inset.value
    if (ins.isNaN() || ins <= 0f) return outer
    return (o - ins).coerceAtLeast(0f).dp
}

fun evenInset(pad: Dp): PaddingValues {
    val v = pad.value
    if (v.isNaN() || v < 0f) return PaddingValues(0.dp)
    return PaddingValues(all = pad)
}

fun controlTrayWidth(composerMaxW: Dp, step: Int): Dp {
    val maxW = composerMaxW.value
    if (maxW.isNaN() || maxW <= 0f) return 0.dp
    if (step <= 0) return composerMaxW
    val width = maxW - step * ControlTrayStepInsetDp
    val floor = minOf(ControlTrayMinWidthDp, maxW * 0.5f)
    return maxOf(width, floor).dp
}

fun glyphStrokeWeight(dark: Boolean): Float =
    if (dark) GlyphStrokeDark else GlyphStrokeLight

fun borderEmphasisWidth(dark: Boolean, active: Boolean): Dp =
    if (active) {
        if (dark) SkeinGeneratedTokens.BorderActiveDark else SkeinGeneratedTokens.BorderActiveLight
    } else {
        SkeinGeneratedTokens.BorderResting
    }

fun blendOver(fg: Color, bg: Color): Color {
    val f = fg.convert(ColorSpaces.Srgb)
    val b = bg.convert(ColorSpaces.Srgb)
    val fa = f.alpha.coerceIn(0f, 1f)
    if (fa >= 1f) return Color(f.red, f.green, f.blue, 1f)
    if (fa <= 0f) return Color(b.red, b.green, b.blue, b.alpha)
    val ba = b.alpha.coerceIn(0f, 1f)
    val outA = fa + ba * (1f - fa)
    if (outA <= 0f) return Color(0f, 0f, 0f, 0f)
    val r = (f.red * fa + b.red * ba * (1f - fa)) / outA
    val g = (f.green * fa + b.green * ba * (1f - fa)) / outA
    val bl = (f.blue * fa + b.blue * ba * (1f - fa)) / outA
    return Color(
        red = r.coerceIn(0f, 1f),
        green = g.coerceIn(0f, 1f),
        blue = bl.coerceIn(0f, 1f),
        alpha = outA.coerceIn(0f, 1f),
    )
}

private fun srgbToLinear(channel: Double): Double {
    val c = channel.coerceIn(0.0, 1.0)
    return if (c <= 0.04045) c / 12.92 else ((c + 0.055) / 1.055).pow(2.4)
}

private fun linearToSrgb(channel: Double): Double {
    val c = channel.coerceIn(0.0, 1.0)
    return if (c <= 0.0031308) 12.92 * c else 1.055 * c.pow(1.0 / 2.4) - 0.055
}

private fun quantize8(channel: Double): Float =
    (channel.coerceIn(0.0, 1.0) * 255.0).roundToInt().coerceIn(0, 255) / 255f

internal fun quantizeRgb8(color: Color): Color {
    val s = color.convert(ColorSpaces.Srgb)
    return Color(
        red = quantize8(s.red.toDouble()),
        green = quantize8(s.green.toDouble()),
        blue = quantize8(s.blue.toDouble()),
        alpha = s.alpha.coerceIn(0f, 1f),
    )
}

fun relativeLuminance(color: Color): Double {
    val s = color.convert(ColorSpaces.Srgb)
    return 0.2126 * srgbToLinear(s.red.toDouble()) +
        0.7152 * srgbToLinear(s.green.toDouble()) +
        0.0722 * srgbToLinear(s.blue.toDouble())
}

fun contrastRatio(fg: Color, bg: Color): Double {
    val f = fg.convert(ColorSpaces.Srgb)
    val b = bg.convert(ColorSpaces.Srgb)
    val effectiveFg = if (f.alpha < 1f) blendOver(f, b) else f
    val l1 = relativeLuminance(effectiveFg)
    val l2 = relativeLuminance(b)
    val hi = max(l1, l2)
    val lo = min(l1, l2)
    return (hi + 0.05) / (lo + 0.05)
}

fun contrastInk(bg: Color): Color =
    if (contrastRatio(DeepInk, bg) >= contrastRatio(PureWhite, bg)) DeepInk else PureWhite

private data class Oklab(val l: Double, val a: Double, val b: Double)

private fun srgbToOklab(color: Color): Oklab {
    val s = color.convert(ColorSpaces.Srgb)
    val r = srgbToLinear(s.red.toDouble())
    val g = srgbToLinear(s.green.toDouble())
    val b = srgbToLinear(s.blue.toDouble())

    val l = 0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b
    val m = 0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b
    val sVal = 0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b

    val lCbrt = cbrt(l)
    val mCbrt = cbrt(m)
    val sCbrt = cbrt(sVal)

    return Oklab(
        l = 0.2104542553 * lCbrt + 0.7936177850 * mCbrt - 0.0040720468 * sCbrt,
        a = 1.9779984951 * lCbrt - 2.4285922050 * mCbrt + 0.4505937099 * sCbrt,
        b = 0.0259040371 * lCbrt + 0.7827717662 * mCbrt - 0.8086757660 * sCbrt,
    )
}

private fun oklabToSrgb(ok: Oklab, alpha: Float): Color {
    val lCbrt = ok.l + 0.3963377774 * ok.a + 0.2158037573 * ok.b
    val mCbrt = ok.l - 0.1055613458 * ok.a - 0.0638541728 * ok.b
    val sCbrt = ok.l - 0.0894841775 * ok.a - 1.2914855480 * ok.b

    val l = lCbrt * lCbrt * lCbrt
    val m = mCbrt * mCbrt * mCbrt
    val sVal = sCbrt * sCbrt * sCbrt

    val rLin = +4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * sVal
    val gLin = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * sVal
    val bLin = -0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * sVal

    return Color(
        red = quantize8(linearToSrgb(rLin)),
        green = quantize8(linearToSrgb(gLin)),
        blue = quantize8(linearToSrgb(bLin)),
        alpha = alpha.coerceIn(0f, 1f),
    )
}

fun mixOklab(a: Color, b: Color, t: Float): Color {
    val clampedT = t.coerceIn(0f, 1f).toDouble()
    val sa = a.convert(ColorSpaces.Srgb)
    val sb = b.convert(ColorSpaces.Srgb)
    if (clampedT <= 0.0) return quantizeRgb8(sa)
    if (clampedT >= 1.0) return quantizeRgb8(sb)

    val labA = srgbToOklab(sa)
    val labB = srgbToOklab(sb)
    val mixed = Oklab(
        l = labA.l + (labB.l - labA.l) * clampedT,
        a = labA.a + (labB.a - labA.a) * clampedT,
        b = labA.b + (labB.b - labA.b) * clampedT,
    )
    val alpha = (sa.alpha + (sb.alpha - sa.alpha) * clampedT).toFloat()
    return oklabToSrgb(mixed, alpha)
}

fun oklchColor(lightness: Float, chroma: Float, hueDegrees: Float, alpha: Float = 1f): Color {
    val rad = hueDegrees.toDouble() * (PI / 180.0)
    val c = chroma.toDouble().coerceAtLeast(0.0)
    return oklabToSrgb(
        Oklab(
            l = lightness.toDouble().coerceIn(0.0, 1.0),
            a = c * cos(rad),
            b = c * sin(rad),
        ),
        alpha,
    )
}

fun deriveOpticalTextMuted(primary: Color, surface: Color, dark: Boolean): Color {
    val baseInk = primary.convert(ColorSpaces.Srgb).copy(alpha = 1f)
    val bg = surface.convert(ColorSpaces.Srgb).copy(alpha = 1f)

    val startAlpha = if (dark) OpticalMutedAlphaDark else OpticalMutedAlphaLight
    val startStep = ceil(startAlpha * 255.0).toInt().coerceIn(1, 255)

    for (step in startStep..255) {
        val alpha = step / 255f
        val cand = quantizeRgb8(blendOver(baseInk.copy(alpha = alpha), bg)).copy(alpha = 1f)
        if (contrastRatio(cand, bg) >= WcagAaMinContrast) {
            return cand
        }
    }

    val target = contrastInk(bg)
    for (step in 1..255) {
        val t = step / 255f
        val cand = mixOklab(baseInk, target, t).copy(alpha = 1f)
        if (contrastRatio(cand, bg) >= WcagAaMinContrast) {
            return cand
        }
    }
    return target
}

internal fun deriveOpticalTextMutedForSurfaces(
    primary: Color,
    surfaces: List<Color>,
    dark: Boolean,
): Color {
    val opaque = surfaces.filter { it.alpha > 0f }.map { it.convert(ColorSpaces.Srgb).copy(alpha = 1f) }
    if (opaque.isEmpty()) return quantizeRgb8(primary).copy(alpha = 1f)
    var worst = opaque.first()
    var worstRatio = contrastRatio(primary, worst)
    for (i in 1 until opaque.size) {
        val s = opaque[i]
        val r = contrastRatio(primary, s)
        if (r < worstRatio) {
            worstRatio = r
            worst = s
        }
    }
    val cand = deriveOpticalTextMuted(primary, worst, dark)
    return ensureContrastOnSurfaces(cand, opaque, dark, WcagAaMinContrast, checkPill = false)
}

/**
 * Ensures [fg] meets at least [minRatio] WCAG contrast against [bg] (matching desktop `EnsureContrast`).
 * If already sufficient, returns [fg] unchanged; otherwise steps alpha up to 1.0 in 1/255 increments,
 * and if opaque still falls short, mixes in Oklab toward [contrastInk] in 1/255 steps.
 */
fun ensureContrast(fg: Color, bg: Color, minRatio: Double): Color {
    if (minRatio <= 1.0 || contrastRatio(fg, bg) >= minRatio) {
        return fg
    }
    val f = fg.convert(ColorSpaces.Srgb)
    val startStep = ceil(f.alpha.coerceIn(0f, 1f) * 255.0).toInt().coerceIn(1, 255)
    for (step in startStep..255) {
        val cand = f.copy(alpha = step / 255f)
        if (contrastRatio(cand, bg) >= minRatio) {
            return cand
        }
    }
    val opaqueFg = f.copy(alpha = 1f)
    val target = contrastInk(bg)
    for (step in 1..255) {
        val cand = mixOklab(opaqueFg, target, step / 255f).copy(alpha = 1f)
        if (contrastRatio(cand, bg) >= minRatio) {
            return cand
        }
    }
    return target
}

/**
 * Computes the WCAG 2.1 SC 1.4.11 (>= 3.0:1) live relay stitch color for a peer card kind hue
 * over the timeline background (`colors.background`), mirroring desktop `PeerRelayStitchColor`.
 */
fun peerRelayStitchColor(kindFg: Color, colors: SkeinColors): Color =
    ensureContrast(
        fg = mixOklab(kindFg, colors.textMuted, 0.35f).copy(alpha = 0.70f),
        bg = colors.background,
        minRatio = WcagNonTextMinContrast,
    )

fun ensureContrastOnSurfaces(
    fg: Color,
    surfaces: List<Color>,
    dark: Boolean,
    minRatio: Double = WcagAaMinContrast,
    checkPill: Boolean = false,
): Color {
    val base = quantizeRgb8(fg.convert(ColorSpaces.Srgb)).copy(alpha = 1f)
    val opaqueSurfaces = surfaces.filter { it.alpha > 0f }.map { it.convert(ColorSpaces.Srgb).copy(alpha = 1f) }
    if (opaqueSurfaces.isEmpty()) return base

    fun meetsAll(c: Color): Boolean {
        for (bg in opaqueSurfaces) {
            if (contrastRatio(c, bg) < minRatio) return false
            if (checkPill) {
                val pillBg = blendOver(c.copy(alpha = 0.14f), bg)
                if (contrastRatio(c, pillBg) < minRatio) return false
            }
        }
        return true
    }

    if (meetsAll(base)) return base
    val target = if (dark) PureWhite else DeepInk
    for (step in 1..100) {
        val t = step / 100f
        val cand = mixOklab(base, target, t).copy(alpha = 1f)
        if (meetsAll(cand)) return cand
    }
    return target
}

fun deriveSidebarRowState(surface: Color, text: Color): Pair<Color, Color> {
    val base = quantizeRgb8(surface.convert(ColorSpaces.Srgb)).copy(alpha = 1f)
    val toward = quantizeRgb8(text.convert(ColorSpaces.Srgb)).copy(alpha = 1f)
    val hover = mixTowardContrast(base, toward, SidebarHoverContrastTarget)
    val selected = mixTowardContrast(base, toward, SidebarSelectedContrastTarget)
    return hover to selected
}

private fun mixTowardContrast(base: Color, toward: Color, target: Double): Color {
    val steps = 400
    for (i in 1..steps) {
        val cand = mixOklab(base, toward, i.toFloat() / steps).copy(alpha = 1f)
        if (contrastRatio(cand, base) >= target) {
            return cand
        }
    }
    return toward
}

fun deriveIdentityPalette(dark: Boolean, surfaces: List<Color>): List<Color> {
    val lightness = if (dark) 0.76f else 0.52f
    val chroma = if (dark) 0.05f else 0.055f
    return IdentityHues.map { hue ->
        val base = oklchColor(lightness, chroma, hue)
        ensureContrastOnSurfaces(base, surfaces, dark, WcagAaMinContrast, checkPill = false)
    }
}
