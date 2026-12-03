package io.github.xinghe98.skein

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import io.github.xinghe98.skein.state.SkeinThemeId
import io.github.xinghe98.skein.ui.components.SKEIN_PILL_TINT_ALPHA
import io.github.xinghe98.skein.ui.theme.SkeinColors
import io.github.xinghe98.skein.ui.theme.skeinColorsFor
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow

class SkeinThemeWcagTest {

    private fun linearize(channel: Float): Double {
        val c = channel.toDouble()
        return if (c <= 0.04045) c / 12.92 else ((c + 0.055) / 1.055).pow(2.4)
    }

    private fun relativeLuminance(color: Color): Double =
        0.2126 * linearize(color.red) +
            0.7152 * linearize(color.green) +
            0.0722 * linearize(color.blue)

    private fun contrastRatio(c1: Color, c2: Color): Double {
        val l1 = relativeLuminance(c1)
        val l2 = relativeLuminance(c2)
        return (max(l1, l2) + 0.05) / (min(l1, l2) + 0.05)
    }

    private fun parseHex(hex: String): Color {
        val clean = hex.trim().removePrefix("#")
        require(clean.length == 6) { "Expected 6-digit hex color, got '$hex'" }
        val r = clean.substring(0, 2).toInt(16)
        val g = clean.substring(2, 4).toInt(16)
        val b = clean.substring(4, 6).toInt(16)
        return Color(r / 255f, g / 255f, b / 255f, 1f)
    }

    private fun toHex(color: Color): String {
        val r = (color.red * 255f + 0.5f).toInt().coerceIn(0, 255)
        val g = (color.green * 255f + 0.5f).toInt().coerceIn(0, 255)
        val b = (color.blue * 255f + 0.5f).toInt().coerceIn(0, 255)
        return String.format("#%02X%02X%02X", r, g, b)
    }

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    private fun assertContrastAtLeast(
        label: String,
        fg: Color,
        bg: Color,
        minRatio: Double,
    ) {
        val ratio = contrastRatio(fg, bg)
        assertTrue(
            "$label failed WCAG check: ${String.format("%.2f", ratio)}:1 < ${String.format("%.2f", minRatio)}:1 " +
                "(fg=${toHex(fg)}, bg=${toHex(bg)})",
            ratio >= minRatio,
        )
    }

    private fun verifyPaletteWcag(name: String, colors: SkeinColors) {
        // 1. Body & muted text across core canvases (WCAG 2.1 SC 1.4.3: >= 4.5:1)
        assertContrastAtLeast("$name text/surface", colors.text, colors.surface, 4.5)
        assertContrastAtLeast("$name text/background", colors.text, colors.background, 4.5)
        assertContrastAtLeast("$name text/surfaceInset", colors.text, colors.surfaceInset, 4.5)
        assertContrastAtLeast("$name text/headerBg", colors.text, colors.headerBg, 4.5)
        assertContrastAtLeast("$name text/composerBg", colors.text, colors.composerBg, 4.5)

        assertContrastAtLeast("$name textMuted/surface", colors.textMuted, colors.surface, 4.5)
        assertContrastAtLeast("$name textMuted/background", colors.textMuted, colors.background, 4.5)
        assertContrastAtLeast("$name textMuted/surfaceInset", colors.textMuted, colors.surfaceInset, 4.5)
        // Disabled primary & outlined buttons use surfaceHover + textMuted
        assertContrastAtLeast("$name disabled textMuted/surfaceHover", colors.textMuted, colors.surfaceHover, 4.5)

        // 2. Primary CTA buttons (accent, Approve badgeSuccess, Steer statusSteer)
        assertContrastAtLeast("$name primary accentText/accent", colors.accentText, colors.accent, 4.5)
        assertContrastAtLeast("$name primary accentText/badgeSuccess", colors.accentText, colors.badgeSuccess, 4.5)
        assertContrastAtLeast("$name primary accentText/statusSteer", colors.accentText, colors.statusSteer, 4.5)

        // 3. Interactive control borders (WCAG 2.1 SC 1.4.11: >= 3.0:1)
        assertContrastAtLeast("$name borderControl/surface", colors.borderControl, colors.surface, 3.0)
        assertContrastAtLeast("$name borderControl/background", colors.borderControl, colors.background, 3.0)
        assertContrastAtLeast("$name borderControl/composerBg", colors.borderControl, colors.composerBg, 3.0)

        // 4. All SkeinPill combinations (surfaceInset + 10% tint) & outlined/bordered buttons
        val semanticAccents = mapOf(
            "accent" to colors.accent,
            "textMuted" to colors.textMuted,
            "badgeSuccess" to colors.badgeSuccess,
            "badgeWarning" to colors.badgeWarning,
            "badgeAddition" to colors.badgeAddition,
            "badgeDeletion" to colors.badgeDeletion,
            "statusInfo" to colors.statusInfo,
            "statusRelay" to colors.statusRelay,
            "statusSteer" to colors.statusSteer,
        )
        semanticAccents.forEach { (tokenName, fg) ->
            val pillBg = lerp(colors.surfaceInset, fg, SKEIN_PILL_TINT_ALPHA)
            assertContrastAtLeast("$name SkeinPill($tokenName)", fg, pillBg, 4.5)
            // Also verify solid surfaceInset (iOS pill fill) and 15% tinted surface (iOS bordered fallback)
            assertContrastAtLeast("$name solidInset($tokenName)", fg, colors.surfaceInset, 4.5)
            val bordered15Bg = lerp(colors.surface, fg, 0.15f)
            assertContrastAtLeast("$name bordered15($tokenName)", fg, bordered15Bg, 4.5)
        }

        // 5. Interactive chips & sync lockout banner
        val selectedChipBg = lerp(colors.surface, colors.accent, 0.14f)
        assertContrastAtLeast("$name selectedChip accent", colors.accent, selectedChipBg, 4.5)
        val lockoutBannerBg = lerp(colors.surfaceInset, colors.badgeWarning, 0.12f)
        assertContrastAtLeast("$name lockoutBanner badgeWarning", colors.badgeWarning, lockoutBannerBg, 4.5)

        // 6. Security blocking dialog fingerprint boxes (text + label + visible semantic border >= 3.0:1)
        assertContrastAtLeast("$name securityBox text/surfaceInset", colors.text, colors.surfaceInset, 7.0)
        assertContrastAtLeast("$name securityBox expectedLabel", colors.badgeSuccess, colors.surfaceInset, 4.5)
        assertContrastAtLeast("$name securityBox actualLabel", colors.badgeDeletion, colors.surfaceInset, 4.5)
        val expectedBorder = lerp(colors.surface, colors.badgeSuccess, 0.65f)
        val actualBorder = lerp(colors.surface, colors.badgeDeletion, 0.65f)
        assertContrastAtLeast("$name securityBox expectedBorder/surface", expectedBorder, colors.surface, 3.0)
        assertContrastAtLeast("$name securityBox actualBorder/surface", actualBorder, colors.surface, 3.0)
    }

    @Test
    fun `all 4 Android themes pass WCAG 2_1 AA contrast and non-text UI boundary ratios`() {
        SkeinThemeId.entries.forEach { themeId ->
            verifyPaletteWcag(themeId.name, skeinColorsFor(themeId))
        }
    }

    @Test
    fun `iOS SkeinTheme swift palettes stay in 1 to 1 parity with Android and pass WCAG 2_1 AA`() {
        val swiftFile = locateRepoFile("apps/ios/Sources/SkeinIOS/Theme/SkeinTheme.swift")
        val swiftSource = swiftFile.readText(Charsets.UTF_8)

        val swiftPalettes = mapOf(
            SkeinThemeId.T3_DARK to "t3Dark",
            SkeinThemeId.T3_LIGHT to "t3Light",
            SkeinThemeId.EVERFOREST to "everforest",
            SkeinThemeId.GRUVBOX to "gruvbox",
        )

        val tokenRegex = Regex("""(\w+)\s*:\s*Color\(hex:\s*"(#[0-9a-fA-F]{6})"\)""")

        swiftPalettes.forEach { (themeId, swiftProp) ->
            val startMarker = "public static let $swiftProp = SkeinPalette("
            val startIdx = swiftSource.indexOf(startMarker)
            assertTrue("Missing Swift palette $swiftProp", startIdx >= 0)
            val endIdx = swiftSource.indexOf("\n    )", startIndex = startIdx)
            assertTrue("Unterminated Swift palette $swiftProp", endIdx > startIdx)
            val block = swiftSource.substring(startIdx, endIdx)

            val parsed = tokenRegex.findAll(block).associate { match ->
                match.groupValues[1] to parseHex(match.groupValues[2])
            }

            val android = skeinColorsFor(themeId)
            val expectedPairs = mapOf(
                "background" to android.background,
                "surface" to android.surface,
                "surfaceHover" to android.surfaceHover,
                "surfaceInset" to android.surfaceInset,
                "headerBg" to android.headerBg,
                "composerBg" to android.composerBg,
                "borderSubtle" to android.borderSubtle,
                "borderControl" to android.borderControl,
                "accent" to android.accent,
                "text" to android.text,
                "textMuted" to android.textMuted,
                "badgeSuccess" to android.badgeSuccess,
                "badgeWarning" to android.badgeWarning,
                "badgeAddition" to android.badgeAddition,
                "badgeDeletion" to android.badgeDeletion,
                "statusInfo" to android.statusInfo,
                "statusRelay" to android.statusRelay,
                "statusSteer" to android.statusSteer,
            )

            expectedPairs.forEach { (key, androidColor) ->
                val iosColor = parsed[key]
                assertNotNull("Missing token '$key' in iOS $swiftProp", iosColor)
                assertEquals(
                    "iOS/Android token drift for $swiftProp.$key",
                    toHex(androidColor),
                    toHex(iosColor!!),
                )
            }

            // Reconstruct SkeinColors directly from parsed iOS hex values and verify WCAG AA
            val iosAccent = parsed.getValue("accent")
            val iosAccentText = if (contrastRatio(Color(0xFF0B0D11), iosAccent) >= contrastRatio(Color.White, iosAccent)) {
                Color(0xFF0B0D11)
            } else {
                Color.White
            }
            val iosPalette = SkeinColors(
                isDark = android.isDark,
                background = parsed.getValue("background"),
                surface = parsed.getValue("surface"),
                surfaceHover = parsed.getValue("surfaceHover"),
                surfaceInset = parsed.getValue("surfaceInset"),
                headerBg = parsed.getValue("headerBg"),
                composerBg = parsed.getValue("composerBg"),
                borderSubtle = parsed.getValue("borderSubtle"),
                borderControl = parsed.getValue("borderControl"),
                accent = iosAccent,
                accentText = iosAccentText,
                text = parsed.getValue("text"),
                textMuted = parsed.getValue("textMuted"),
                badgeSuccess = parsed.getValue("badgeSuccess"),
                badgeWarning = parsed.getValue("badgeWarning"),
                badgeAddition = parsed.getValue("badgeAddition"),
                badgeDeletion = parsed.getValue("badgeDeletion"),
                statusInfo = parsed.getValue("statusInfo"),
                statusRelay = parsed.getValue("statusRelay"),
                statusSteer = parsed.getValue("statusSteer"),
            )
            verifyPaletteWcag("iOS-$swiftProp", iosPalette)
        }
    }

    @Test
    fun `iOS AccentColor colorset provides WCAG AA light and dark variants`() {
        val accentJsonFile = locateRepoFile(
            "apps/ios/Sources/SkeinIOS/Resources/Assets.xcassets/AccentColor.colorset/Contents.json",
        )
        val root = Json.parseToJsonElement(accentJsonFile.readText(Charsets.UTF_8)).jsonObject
        val entries = root.getValue("colors").jsonArray
        assertTrue("AccentColor must define both Light and Dark appearances", entries.size >= 2)

        var lightColor: Color? = null
        var darkColor: Color? = null

        entries.forEach { elem ->
            val obj = elem.jsonObject
            val comps = obj.getValue("color").jsonObject.getValue("components").jsonObject
            val color = Color(
                red = comps.getValue("red").jsonPrimitive.content.toFloat(),
                green = comps.getValue("green").jsonPrimitive.content.toFloat(),
                blue = comps.getValue("blue").jsonPrimitive.content.toFloat(),
                alpha = comps.getValue("alpha").jsonPrimitive.content.toFloat(),
            )
            val appearances = obj["appearances"]?.jsonArray
            val isDarkAppearance = appearances?.any {
                it.jsonObject["appearance"]?.jsonPrimitive?.content == "luminosity" &&
                    it.jsonObject["value"]?.jsonPrimitive?.content == "dark"
            } == true
            if (isDarkAppearance) {
                darkColor = color
            } else {
                lightColor = color
            }
        }

        assertNotNull("AccentColor light variant missing", lightColor)
        assertNotNull("AccentColor dark variant missing", darkColor)

        val t3Light = skeinColorsFor(SkeinThemeId.T3_LIGHT)
        val t3Dark = skeinColorsFor(SkeinThemeId.T3_DARK)

        assertContrastAtLeast("AccentColor(Light) on white surface", lightColor!!, t3Light.surface, 4.5)
        assertContrastAtLeast("AccentColor(Light) on light background", lightColor!!, t3Light.background, 4.5)
        assertContrastAtLeast("AccentColor(Dark) on dark surface", darkColor!!, t3Dark.surface, 4.5)
        assertContrastAtLeast("AccentColor(Dark) on dark background", darkColor!!, t3Dark.background, 4.5)
    }
}
