package io.github.xinghe98.skein

import androidx.compose.ui.text.font.FontFamily
import io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import io.github.xinghe98.skein.ui.theme.SkeinUiFontAssetFileName
import io.github.xinghe98.skein.ui.theme.buildSkeinTypography
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class SkeinTypographyTest {

    private fun locateRepoFile(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    @Test
    fun `buildSkeinTypography wires injected font family into all 14 sans slots and preserves monospace slots`() {
        val customFamily: FontFamily = FontFamily.Serif
        val typography = buildSkeinTypography(customFamily)

        val sansSlots = linkedMapOf(
            "displayLarge" to typography.displayLarge,
            "displayMedium" to typography.displayMedium,
            "displaySmall" to typography.displaySmall,
            "headlineLarge" to typography.headlineLarge,
            "headlineMedium" to typography.headlineMedium,
            "headlineSmall" to typography.headlineSmall,
            "titleLarge" to typography.titleLarge,
            "titleMedium" to typography.titleMedium,
            "titleSmall" to typography.titleSmall,
            "bodyLarge" to typography.bodyLarge,
            "bodyMedium" to typography.bodyMedium,
            "bodySmall" to typography.bodySmall,
            "labelLarge" to typography.labelLarge,
            "labelMedium" to typography.labelMedium,
        )
        assertEquals("Expected all 14 sans-serif Material 3 slots", 14, sansSlots.size)
        sansSlots.forEach { (slotName, style) ->
            assertEquals("Expected $slotName to use injected sans FontFamily", customFamily, style.fontFamily)
        }

        assertEquals("labelSmall must stay monospace", FontFamily.Monospace, typography.labelSmall.fontFamily)
        assertEquals("monoSmall must stay monospace", FontFamily.Monospace, SkeinTypographyTokens.monoSmall.fontFamily)
        assertEquals("monoMedium must stay monospace", FontFamily.Monospace, SkeinTypographyTokens.monoMedium.fontFamily)
        assertEquals("monoLarge must stay monospace", FontFamily.Monospace, SkeinTypographyTokens.monoLarge.fontFamily)
    }

    @Test
    fun `generated typography tokens match single-source design tokens JSON and iOS Swift tokens`() {
        val tokensFile = locateRepoFile("design/tokens.json")
        val root = Json.parseToJsonElement(tokensFile.readText(Charsets.UTF_8)).jsonObject
        val typo = root.getValue("typography").jsonObject

        val expectedFamily = typo.getValue("ui_font_family").jsonPrimitive.content
        val expectedAsset = typo.getValue("ui_font_asset").jsonPrimitive.content
        val expectedRegular = typo.getValue("vf_weight_regular").jsonPrimitive.int
        val expectedMedium = typo.getValue("vf_weight_medium").jsonPrimitive.int
        val expectedSemibold = typo.getValue("vf_weight_semibold").jsonPrimitive.int
        val expectedBold = typo.getValue("vf_weight_bold").jsonPrimitive.int

        assertEquals("MiSans VF", expectedFamily)
        assertEquals("design/fonts/ttf/MiSansVF.ttf", expectedAsset)
        assertEquals(330, expectedRegular)
        assertEquals(380, expectedMedium)
        assertEquals(520, expectedSemibold)
        assertEquals(630, expectedBold)

        assertEquals(expectedFamily, SkeinGeneratedTokens.UiFontFamily)
        assertEquals(expectedAsset, SkeinGeneratedTokens.UiFontAsset)
        assertEquals("MiSansVF.ttf", SkeinUiFontAssetFileName)
        assertEquals(expectedRegular, SkeinGeneratedTokens.UiFontVfWeightRegular)
        assertEquals(expectedMedium, SkeinGeneratedTokens.UiFontVfWeightMedium)
        assertEquals(expectedSemibold, SkeinGeneratedTokens.UiFontVfWeightSemibold)
        assertEquals(expectedBold, SkeinGeneratedTokens.UiFontVfWeightBold)

        val swiftTokens = locateRepoFile("apps/mobile/iosApp/SkeinLiveActivityWidget/SkeinWidgetColorsGen.swift")
            .readText(Charsets.UTF_8)
        assertTrue(swiftTokens.contains("""public static let uiFontFamily: String = "$expectedFamily""""))
        assertTrue(swiftTokens.contains("""public static let uiFontAsset: String = "$expectedAsset""""))
        assertTrue(swiftTokens.contains("public static let uiFontVfWeightRegular: Int = $expectedRegular"))
        assertTrue(swiftTokens.contains("public static let uiFontVfWeightMedium: Int = $expectedMedium"))
        assertTrue(swiftTokens.contains("public static let uiFontVfWeightSemibold: Int = $expectedSemibold"))
        assertTrue(swiftTokens.contains("public static let uiFontVfWeightBold: Int = $expectedBold"))
    }

    @Test
    fun `canonical MiSansVF ttf exists on disk with valid TrueType SFNT magic header`() {
        val fontFile = locateRepoFile(SkeinGeneratedTokens.UiFontAsset)
        assertTrue("Expected canonical variable font at ${fontFile.path}", fontFile.isFile)
        assertTrue("Expected non-trivial MiSansVF.ttf payload", fontFile.length() > 1_000_000L)

        val magic = ByteArray(4)
        fontFile.inputStream().use { stream ->
            assertEquals("Expected 4-byte SFNT header", 4, stream.read(magic))
        }
        assertArrayEquals(
            "Expected TrueType SFNT magic 00 01 00 00",
            byteArrayOf(0x00, 0x01, 0x00, 0x00),
            magic,
        )
    }

    @Test
    fun `SkeinCommonComponents has zero hardcoded FontFamily SansSerif overrides`() {
        val componentsFile = locateRepoFile(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SkeinCommonComponents.kt",
        )
        val source = componentsFile.readText(Charsets.UTF_8)
        assertFalse(
            "SkeinCommonComponents.kt must inherit MaterialTheme typography instead of hardcoding FontFamily.SansSerif",
            source.contains("FontFamily.SansSerif"),
        )
    }

    @Test
    fun `iOS Info plist declares UIAppFonts and project yml bundles MiSansVF only in main app target`() {
        val plistFile = locateRepoFile("apps/mobile/iosApp/SkeinApp/Info.plist")
        val plist = plistFile.readText(Charsets.UTF_8)
        val uiAppFontsRegex = Regex(
            """<key>UIAppFonts</key>\s*<array>\s*<string>${Regex.escape(SkeinUiFontAssetFileName)}</string>\s*</array>""",
        )
        assertTrue(
            "Info.plist must register $SkeinUiFontAssetFileName in UIAppFonts",
            uiAppFontsRegex.containsMatchIn(plist),
        )

        val projectYmlFile = locateRepoFile("apps/mobile/iosApp/project.yml")
        val projectYml = projectYmlFile.readText(Charsets.UTF_8)
        val widgetMarker = "\n  SkeinLiveActivityWidget:"
        val splitIdx = projectYml.indexOf(widgetMarker)
        assertTrue("Expected SkeinLiveActivityWidget target in project.yml", splitIdx > 0)

        val mainTargetSection = projectYml.substring(0, splitIdx)
        val widgetTargetSection = projectYml.substring(splitIdx)

        val resourcePathMatch = Regex(
            """-\s*path:\s*(\S*design/fonts/ttf/MiSansVF\.ttf)\s*\r?\n\s*buildPhase:\s*resources""",
        ).find(mainTargetSection)
        assertNotNull(
            "project.yml Skein app target must bundle design/fonts/ttf/MiSansVF.ttf in buildPhase: resources",
            resourcePathMatch,
        )
        val resolvedFont = File(projectYmlFile.parentFile, resourcePathMatch!!.groupValues[1]).canonicalFile
        assertEquals(
            "project.yml relative font path must resolve to canonical design/fonts/ttf/MiSansVF.ttf",
            locateRepoFile(SkeinGeneratedTokens.UiFontAsset).canonicalFile,
            resolvedFont,
        )
        assertFalse(
            "SkeinLiveActivityWidget must NOT bundle MiSansVF.ttf under WidgetKit's 30 MB Jetsam budget",
            widgetTargetSection.contains(SkeinUiFontAssetFileName),
        )
    }
}
