package io.github.xinghe98.skein

import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.ui.theme.SkeinChatTypography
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
    fun `SkeinChatTypography uses native system sans and monospace with exact mobile chat ramp`() {
        assertEquals(FontFamily.Default, SkeinChatTypography.fontFamily)

        val systemSansStyles = linkedMapOf(
            "body" to SkeinChatTypography.body,
            "heading1" to SkeinChatTypography.heading1,
            "heading2" to SkeinChatTypography.heading2,
            "heading3" to SkeinChatTypography.heading3,
            "heading4" to SkeinChatTypography.heading4,
            "heading5" to SkeinChatTypography.heading5,
            "heading6" to SkeinChatTypography.heading6,
            "calloutTitle" to SkeinChatTypography.calloutTitle,
            "tableCell" to SkeinChatTypography.tableCell,
            "tableHeader" to SkeinChatTypography.tableHeader,
            "composerInput" to SkeinChatTypography.composerInput,
            "thoughtBody" to SkeinChatTypography.thoughtBody,
            "thoughtHeadingLarge" to SkeinChatTypography.thoughtHeadingLarge,
            "thoughtHeadingSmall" to SkeinChatTypography.thoughtHeadingSmall,
            "thoughtCalloutTitle" to SkeinChatTypography.thoughtCalloutTitle,
            "thoughtTableCell" to SkeinChatTypography.thoughtTableCell,
            "thoughtTableHeader" to SkeinChatTypography.thoughtTableHeader,
            "author" to SkeinChatTypography.author,
            "activitySummaryTitle" to SkeinChatTypography.activitySummaryTitle,
            "activityRowTitle" to SkeinChatTypography.activityRowTitle,
            "activitySubtitle" to SkeinChatTypography.activitySubtitle,
            "meta" to SkeinChatTypography.meta,
        )
        systemSansStyles.forEach { (name, style) ->
            assertEquals("Expected $name to use native OS system sans", FontFamily.Default, style.fontFamily)
        }

        val monoStyles = linkedMapOf(
            "codeBlock" to SkeinChatTypography.codeBlock,
            "codeBlockHeader" to SkeinChatTypography.codeBlockHeader,
            "thoughtCodeBlock" to SkeinChatTypography.thoughtCodeBlock,
            "activityCommandTitle" to SkeinChatTypography.activityCommandTitle,
            "activityDetailMono" to SkeinChatTypography.activityDetailMono,
            "metaMono" to SkeinChatTypography.metaMono,
        )
        monoStyles.forEach { (name, style) ->
            assertEquals("Expected $name to use system monospace", FontFamily.Monospace, style.fontFamily)
        }

        // Exact Atelier Editorial mobile chat ramp assertions (1:1 parity with desktop 6-level ladder)
        assertEquals(16.sp, SkeinChatTypography.body.fontSize)
        assertEquals(25.sp, SkeinChatTypography.body.lineHeight)
        assertEquals(FontWeight.Normal, SkeinChatTypography.body.fontWeight)

        assertEquals(22.sp, SkeinChatTypography.heading1.fontSize)
        assertEquals(28.sp, SkeinChatTypography.heading1.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.heading1.fontWeight)
        assertEquals((-0.3).sp, SkeinChatTypography.heading1.letterSpacing)

        assertEquals(19.sp, SkeinChatTypography.heading2.fontSize)
        assertEquals(25.sp, SkeinChatTypography.heading2.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.heading2.fontWeight)
        assertEquals((-0.2).sp, SkeinChatTypography.heading2.letterSpacing)

        assertEquals(17.sp, SkeinChatTypography.heading3.fontSize)
        assertEquals(23.sp, SkeinChatTypography.heading3.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.heading3.fontWeight)
        assertEquals((-0.1).sp, SkeinChatTypography.heading3.letterSpacing)

        assertEquals(16.sp, SkeinChatTypography.heading4.fontSize)
        assertEquals(22.sp, SkeinChatTypography.heading4.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.heading4.fontWeight)
        assertEquals(0.sp, SkeinChatTypography.heading4.letterSpacing)

        assertEquals(15.sp, SkeinChatTypography.heading5.fontSize)
        assertEquals(21.sp, SkeinChatTypography.heading5.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.heading5.fontWeight)
        assertEquals(0.sp, SkeinChatTypography.heading5.letterSpacing)

        assertEquals(14.sp, SkeinChatTypography.heading6.fontSize)
        assertEquals(20.sp, SkeinChatTypography.heading6.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.heading6.fontWeight)
        assertEquals(0.sp, SkeinChatTypography.heading6.letterSpacing)

        assertEquals(16.sp, SkeinChatTypography.calloutTitle.fontSize)
        assertEquals(22.sp, SkeinChatTypography.calloutTitle.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.calloutTitle.fontWeight)

        assertEquals(14.sp, SkeinChatTypography.inlineCodeSize)
        assertEquals(18.5.sp, SkeinChatTypography.headingInlineCodeSize(1))
        assertEquals(16.sp, SkeinChatTypography.headingInlineCodeSize(2))
        assertEquals(14.5.sp, SkeinChatTypography.headingInlineCodeSize(3))
        assertEquals(14.sp, SkeinChatTypography.headingInlineCodeSize(4))
        assertEquals(14.sp, SkeinChatTypography.headingInlineCodeSize(6))

        assertEquals(13.5.sp, SkeinChatTypography.codeBlock.fontSize)
        assertEquals(20.sp, SkeinChatTypography.codeBlock.lineHeight)
        assertEquals(12.sp, SkeinChatTypography.codeBlockHeader.fontSize)
        assertEquals(16.sp, SkeinChatTypography.codeBlockHeader.lineHeight)

        assertEquals(14.5.sp, SkeinChatTypography.tableCell.fontSize)
        assertEquals(21.sp, SkeinChatTypography.tableCell.lineHeight)
        assertEquals("tnum", SkeinChatTypography.tableCell.fontFeatureSettings)
        assertEquals(14.5.sp, SkeinChatTypography.tableHeader.fontSize)
        assertEquals(21.sp, SkeinChatTypography.tableHeader.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.tableHeader.fontWeight)
        assertEquals("tnum", SkeinChatTypography.tableHeader.fontFeatureSettings)
        assertEquals(13.5.sp, SkeinChatTypography.tableInlineCodeSize)

        assertEquals(16.sp, SkeinChatTypography.composerInput.fontSize)
        assertEquals(22.sp, SkeinChatTypography.composerInput.lineHeight)

        assertEquals(14.sp, SkeinChatTypography.thoughtBody.fontSize)
        assertEquals(21.sp, SkeinChatTypography.thoughtBody.lineHeight)
        assertEquals(15.sp, SkeinChatTypography.thoughtHeadingLarge.fontSize)
        assertEquals(21.sp, SkeinChatTypography.thoughtHeadingLarge.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.thoughtHeadingLarge.fontWeight)
        assertEquals(14.sp, SkeinChatTypography.thoughtHeadingSmall.fontSize)
        assertEquals(20.sp, SkeinChatTypography.thoughtHeadingSmall.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.thoughtHeadingSmall.fontWeight)
        assertEquals(14.sp, SkeinChatTypography.thoughtCalloutTitle.fontSize)
        assertEquals(20.sp, SkeinChatTypography.thoughtCalloutTitle.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.thoughtCalloutTitle.fontWeight)
        assertEquals(12.5.sp, SkeinChatTypography.thoughtInlineCodeSize)
        assertEquals(12.sp, SkeinChatTypography.thoughtCodeBlock.fontSize)
        assertEquals(18.sp, SkeinChatTypography.thoughtCodeBlock.lineHeight)
        assertEquals(13.5.sp, SkeinChatTypography.thoughtTableCell.fontSize)
        assertEquals(20.sp, SkeinChatTypography.thoughtTableCell.lineHeight)
        assertEquals(13.5.sp, SkeinChatTypography.thoughtTableHeader.fontSize)
        assertEquals(20.sp, SkeinChatTypography.thoughtTableHeader.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.thoughtTableHeader.fontWeight)
        assertEquals(12.sp, SkeinChatTypography.thoughtTableInlineCodeSize)

        assertEquals(13.5.sp, SkeinChatTypography.author.fontSize)
        assertEquals(18.sp, SkeinChatTypography.author.lineHeight)
        assertEquals(FontWeight.SemiBold, SkeinChatTypography.author.fontWeight)
        assertEquals(15.sp, SkeinChatTypography.activitySummaryTitle.fontSize)
        assertEquals(20.sp, SkeinChatTypography.activitySummaryTitle.lineHeight)
        assertEquals(FontWeight.Medium, SkeinChatTypography.activitySummaryTitle.fontWeight)
        assertEquals(14.sp, SkeinChatTypography.activityRowTitle.fontSize)
        assertEquals(20.sp, SkeinChatTypography.activityRowTitle.lineHeight)
        assertEquals(FontWeight.Medium, SkeinChatTypography.activityRowTitle.fontWeight)
        assertEquals(13.5.sp, SkeinChatTypography.activityCommandTitle.fontSize)
        assertEquals(19.sp, SkeinChatTypography.activityCommandTitle.lineHeight)
        assertEquals(FontWeight.Medium, SkeinChatTypography.activityCommandTitle.fontWeight)
        assertEquals(13.sp, SkeinChatTypography.activitySubtitle.fontSize)
        assertEquals(18.sp, SkeinChatTypography.activitySubtitle.lineHeight)
        assertEquals(12.5.sp, SkeinChatTypography.activityDetailMono.fontSize)
        assertEquals(18.sp, SkeinChatTypography.activityDetailMono.lineHeight)
        assertEquals(12.sp, SkeinChatTypography.meta.fontSize)
        assertEquals(16.sp, SkeinChatTypography.meta.lineHeight)
        assertEquals(12.sp, SkeinChatTypography.metaMono.fontSize)
        assertEquals(16.sp, SkeinChatTypography.metaMono.lineHeight)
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

        assertEquals("Geist", expectedFamily)
        assertEquals("design/fonts/ttf/GeistVF.ttf", expectedAsset)
        assertEquals(400, expectedRegular)
        assertEquals(500, expectedMedium)
        assertEquals(600, expectedSemibold)
        assertEquals(700, expectedBold)

        assertEquals(expectedFamily, SkeinGeneratedTokens.UiFontFamily)
        assertEquals(expectedAsset, SkeinGeneratedTokens.UiFontAsset)
        assertEquals("GeistVF.ttf", SkeinUiFontAssetFileName)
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
    fun `canonical GeistVF ttf exists on disk with valid TrueType SFNT magic header`() {
        val fontFile = locateRepoFile(SkeinGeneratedTokens.UiFontAsset)
        assertTrue("Expected canonical variable font at ${fontFile.path}", fontFile.isFile)
        assertTrue("Expected non-trivial GeistVF.ttf payload", fontFile.length() > 64_000L)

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
    fun `iOS Info plist declares UIAppFonts and project yml bundles GeistVF only in main app target`() {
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
            """-\s*path:\s*(\S*design/fonts/ttf/GeistVF\.ttf)\s*\r?\n\s*buildPhase:\s*resources""",
        ).find(mainTargetSection)
        assertNotNull(
            "project.yml Skein app target must bundle design/fonts/ttf/GeistVF.ttf in buildPhase: resources",
            resourcePathMatch,
        )
        val resolvedFont = File(projectYmlFile.parentFile, resourcePathMatch!!.groupValues[1]).canonicalFile
        assertEquals(
            "project.yml relative font path must resolve to canonical design/fonts/ttf/GeistVF.ttf",
            locateRepoFile(SkeinGeneratedTokens.UiFontAsset).canonicalFile,
            resolvedFont,
        )
        assertFalse(
            "SkeinLiveActivityWidget must NOT bundle GeistVF.ttf under WidgetKit's 30 MB Jetsam budget",
            widgetTargetSection.contains(SkeinUiFontAssetFileName),
        )
    }
}
