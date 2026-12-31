package io.github.xinghe98.skein

import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.ui.theme.SkeinGeneratedTokens
import io.github.xinghe98.skein.ui.theme.SkeinTokens
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.File

class DesignLintTest {

    private data class LintViolation(
        val file: String,
        val line: Int,
        val detail: String,
    ) {
        override fun toString(): String = "$file:$line: $detail"
    }

    private val allowedColorTokenFiles = setOf(
        "SkeinTokensGen.kt",
        "SkeinTheme.kt",
        "SkeinTokens.kt",
        "QrCodeRenderer.kt",
        "BrandIcons.kt",
    )

    private val rawColorCtorRegex = Regex("""\bColor\s*\(""")
    private val androidGraphicsRawColorRegex = Regex("""android\.graphics\.Color\.(rgb|argb|parseColor|valueOf)\s*\(""")
    private val namedRawComposeColorRegex = Regex(
        """\bColor\.(Red|Green|Blue|Yellow|Cyan|Magenta|Gray|DarkGray|LightGray|White|Black)\b""",
    )

    private val forbiddenTelemetryTerms = listOf(
        "zero telemetry",
        "zero-telemetry",
        "0 telemetry",
        "no telemetry",
        "零遥测",
        "无遥测",
    )

    private val forbiddenCoreLibraryTerms = listOf(
        "MyGo",
        "Direct3D",
        "D3D11",
        "Ghostty",
        "Lualine",
        "folke/",
        "alma-relay",
        "KMP",
        "Go Mobile",
        "XCFramework",
        "gomobile",
        "ZXing",
        "AVFoundation",
    )

    private fun locateRepoPath(relativePath: String): File {
        return generateSequence(File(".").absoluteFile) { it.parentFile }
            .map { File(it, relativePath) }
            .firstOrNull { it.exists() }
            ?: error("Could not locate $relativePath from ${File(".").absolutePath}")
    }

    private fun stripInlineLineComment(line: String): String {
        val idx = line.indexOf("//")
        return if (idx >= 0) line.substring(0, idx) else line
    }

    private fun auditKotlinFile(fileName: String, content: String): List<LintViolation> {
        if (fileName in allowedColorTokenFiles || fileName.endsWith("Test.kt")) {
            return emptyList()
        }
        val violations = mutableListOf<LintViolation>()
        var inBlockComment = false

        content.lineSequence().forEachIndexed { zeroIdx, rawLine ->
            val lineNo = zeroIdx + 1
            val trimmed = rawLine.trim()

            if (inBlockComment) {
                if (trimmed.contains("*/")) {
                    inBlockComment = false
                }
                return@forEachIndexed
            }
            if (trimmed.startsWith("/*")) {
                if (!trimmed.contains("*/")) {
                    inBlockComment = true
                }
                return@forEachIndexed
            }
            if (trimmed.isEmpty() || trimmed.startsWith("//") || trimmed.startsWith("*")) {
                return@forEachIndexed
            }
            if (rawLine.contains("design-lint:allow")) {
                return@forEachIndexed
            }

            val code = stripInlineLineComment(rawLine)
            if (rawColorCtorRegex.containsMatchIn(code)) {
                violations += LintViolation(
                    file = fileName,
                    line = lineNo,
                    detail = "raw Color(...) literal (use SkeinTheme.colors / SkeinTheme.tokens or // design-lint:allow)",
                )
            }
            if (androidGraphicsRawColorRegex.containsMatchIn(code)) {
                violations += LintViolation(
                    file = fileName,
                    line = lineNo,
                    detail = "raw android.graphics.Color literal (use theme tokens or // design-lint:allow)",
                )
            }
            namedRawComposeColorRegex.findAll(code).forEach { match ->
                val colorName = match.groupValues[1]
                violations += LintViolation(
                    file = fileName,
                    line = lineNo,
                    detail = "raw Color.$colorName literal (use SkeinTheme.colors / SkeinTheme.tokens or // design-lint:allow)",
                )
            }
        }
        return violations
    }

    private fun auditTelemetryText(fileLabel: String, content: String): List<LintViolation> {
        val violations = mutableListOf<LintViolation>()
        content.lineSequence().forEachIndexed { zeroIdx, rawLine ->
            val lower = rawLine.lowercase()
            forbiddenTelemetryTerms.forEach { term ->
                if (lower.contains(term.lowercase())) {
                    violations += LintViolation(
                        file = fileLabel,
                        line = zeroIdx + 1,
                        detail = "forbidden telemetry marketing phrase '$term' found in user-facing strings",
                    )
                }
            }
        }
        return violations
    }

    private fun auditLocaleJsonCoreLibraryTerms(fileLabel: String, jsonText: String): List<LintViolation> {
        val violations = mutableListOf<LintViolation>()
        val root = Json.parseToJsonElement(jsonText).jsonObject
        var entryIndex = 0
        root.forEach { (key, elem) ->
            entryIndex += 1
            val value = elem.jsonPrimitive.content
            val lower = value.lowercase()
            forbiddenCoreLibraryTerms.forEach { term ->
                if (lower.contains(term.lowercase())) {
                    violations += LintViolation(
                        file = fileLabel,
                        line = entryIndex,
                        detail = "forbidden internal library/framework term '$term' in locale key '$key': \"$value\"",
                    )
                }
            }
        }
        return violations
    }

    @Test
    fun `production KMP Kotlin sources contain zero raw color literals outside design token files`() {
        val roots = listOf(
            locateRepoPath("apps/mobile/shared/src/commonMain/kotlin"),
            locateRepoPath("apps/mobile/shared/src/androidMain/kotlin"),
            locateRepoPath("apps/mobile/shared/src/iosMain/kotlin"),
            locateRepoPath("apps/mobile/androidApp/src/main/kotlin"),
        )
        val ktFiles = roots.flatMap { root ->
            root.walkTopDown().filter { it.isFile && it.extension == "kt" }.toList()
        }.sortedBy { it.path }
        assertTrue("Expected production Kotlin files under apps/mobile", ktFiles.size >= 20)

        val violations = ktFiles.flatMap { file ->
            auditKotlinFile(file.name, file.readText(Charsets.UTF_8))
        }
        assertTrue(
            "Found raw color design-lint violations:\n${violations.joinToString("\n")}",
            violations.isEmpty(),
        )
    }

    @Test
    fun `single-source mobile catalogs and Android strings contain zero telemetry marketing copy`() {
        val filesToAudit = listOf(
            locateRepoPath("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/i18n/SkeinStringsGen.kt"),
            locateRepoPath("locales/mobile/en-US.json"),
            locateRepoPath("locales/mobile/zh-CN.json"),
            locateRepoPath("apps/mobile/androidApp/src/main/res/values/strings.xml"),
        )

        val violations = filesToAudit.flatMap { file ->
            auditTelemetryText(file.name, file.readText(Charsets.UTF_8))
        }
        assertTrue(
            "Found forbidden telemetry marketing phrases:\n${violations.joinToString("\n")}",
            violations.isEmpty(),
        )
    }

    @Test
    fun `mobile locale catalogs contain zero core library or framework implementation terms`() {
        val localeFiles = listOf(
            locateRepoPath("locales/mobile/en-US.json"),
            locateRepoPath("locales/mobile/zh-CN.json"),
        )

        val violations = localeFiles.flatMap { file ->
            auditLocaleJsonCoreLibraryTerms(file.name, file.readText(Charsets.UTF_8))
        }
        assertTrue(
            "Found forbidden core library/framework terms in mobile user-facing copy:\n${violations.joinToString("\n")}",
            violations.isEmpty(),
        )
    }

    @Test
    fun `commonMain is strictly multiplatform and mobile contains zero vim plugin or WebView references`() {
        val commonRoot = locateRepoPath("apps/mobile/shared/src/commonMain/kotlin")
        val commonViolations = mutableListOf<LintViolation>()
        val forbiddenCommonPatterns = listOf(
            Regex("""^\s*import\s+android\.""") to "Android platform import in commonMain",
            Regex("""^\s*import\s+java\.""") to "JVM java.* import in commonMain",
            Regex("""\bR\.string\.""") to "Android R.string.* reference in commonMain",
            Regex("""\bBuildConfig\b""") to "Android BuildConfig reference in commonMain",
        )

        commonRoot.walkTopDown()
            .filter { it.isFile && it.extension == "kt" }
            .forEach { file ->
                var inBlockComment = false
                file.readText(Charsets.UTF_8).lineSequence().forEachIndexed { idx, line ->
                    val trimmed = line.trim()
                    if (inBlockComment) {
                        if (trimmed.contains("*/")) inBlockComment = false
                        return@forEachIndexed
                    }
                    if (trimmed.startsWith("/*")) {
                        if (!trimmed.contains("*/")) inBlockComment = true
                        return@forEachIndexed
                    }
                    if (trimmed.isEmpty() || trimmed.startsWith("//") || trimmed.startsWith("*")) {
                        return@forEachIndexed
                    }
                    val code = stripInlineLineComment(line)
                    forbiddenCommonPatterns.forEach { (regex, reason) ->
                        if (regex.containsMatchIn(code)) {
                            commonViolations += LintViolation(file.name, idx + 1, reason)
                        }
                    }
                }
            }
        assertTrue(
            "commonMain purity violations:\n${commonViolations.joinToString("\n")}",
            commonViolations.isEmpty(),
        )

        // Architecture red lines: zero Vim, Lua plugin, MyGo, or WebView anywhere in apps/mobile
        val mobileRoots = listOf(
            locateRepoPath("apps/mobile/shared/src/commonMain/kotlin"),
            locateRepoPath("apps/mobile/shared/src/androidMain/kotlin"),
            locateRepoPath("apps/mobile/shared/src/iosMain/kotlin"),
            locateRepoPath("apps/mobile/androidApp/src/main/kotlin"),
        )
        val archViolations = mutableListOf<LintViolation>()
        val forbiddenArchPatterns = listOf(
            Regex("""internal/vim""") to "forbidden desktop-only internal/vim reference in mobile",
            Regex("""internal/plugin""") to "forbidden desktop-only internal/plugin reference in mobile",
            Regex("""github\.com/egoist/mygo""") to "forbidden MyGo desktop UI reference in mobile",
            Regex("""android\.webkit\.WebView""") to "forbidden WebView import in mobile",
        )
        mobileRoots.flatMap { it.walkTopDown().filter { f -> f.isFile && f.extension == "kt" }.toList() }
            .forEach { file ->
                file.readText(Charsets.UTF_8).lineSequence().forEachIndexed { idx, line ->
                    val code = stripInlineLineComment(line)
                    forbiddenArchPatterns.forEach { (regex, reason) ->
                        if (regex.containsMatchIn(code)) {
                            archViolations += LintViolation(file.name, idx + 1, reason)
                        }
                    }
                }
            }
        assertTrue(
            "Architecture red-line violations:\n${archViolations.joinToString("\n")}",
            archViolations.isEmpty(),
        )
    }

    @Test
    fun `design lint self-check enforces raw color and telemetry string rules accurately`() {
        val sampleScreen = """
            package io.github.xinghe98.skein.ui.screens
            fun sample() {
                val okTransparent = Color.Transparent
                val okAllowed = Color(0xFF111111) // design-lint:allow
                val okBrush = SolidColor(colors.accent)
                val badHex = Color(0xFFFF0000)
                val badNamed = Color.Red
                val badBlack = Color.Black
                val badAndroidColor = android.graphics.Color.parseColor("#ff0000")
            }
        """.trimIndent()

        val violations = auditKotlinFile("SampleScreen.kt", sampleScreen)
        assertEquals("Expected 4 violations in SampleScreen.kt, got: $violations", 4, violations.size)

        // Token definition files are exempt
        assertTrue(auditKotlinFile("SkeinTokensGen.kt", sampleScreen).isEmpty())
        assertTrue(auditKotlinFile("SkeinTheme.kt", sampleScreen).isEmpty())
        assertTrue(auditKotlinFile("SkeinTokens.kt", sampleScreen).isEmpty())
        assertTrue(auditKotlinFile("QrCodeRenderer.kt", sampleScreen).isEmpty())
        assertTrue(auditKotlinFile("BrandIcons.kt", sampleScreen).isEmpty())

        // Telemetry marketing phrase detection across English & Chinese variants
        val badStrings = """
            Private zero telemetry client
            Zero-Telemetry guarantee
            0 telemetry collected
            No telemetry ever
            真正的零遥测中继
            完全无遥测架构
        """.trimIndent()
        val telemetryViolations = auditTelemetryText("SkeinStringsGen.kt", badStrings)
        assertEquals("Expected all 6 forbidden telemetry terms caught, got: $telemetryViolations", 6, telemetryViolations.size)

        val badLocaleJson = """
            {
              "k1": "Built with MyGo and Direct3D / D3D11",
              "k2": "Styled after Ghostty, Lualine, and folke/ snacks",
              "k3": "Relays via alma-relay over KMP Go Mobile XCFramework gomobile",
              "k4": "Scans with ZXing and AVFoundation"
            }
        """.trimIndent()
        val libViolations = auditLocaleJsonCoreLibraryTerms("en-US.json", badLocaleJson)
        assertEquals(
            "Expected all 13 forbidden core library terms caught, got: $libViolations",
            forbiddenCoreLibraryTerms.size,
            libViolations.size,
        )
    }

    @Test
    fun `single-source layout tokens uphold 48dp pill touch target and prose-over-composer width hierarchy`() {
        assertTrue(
            "MobileComposerPillHeight must be >= 48.dp for touch target compliance, got ${SkeinTokens.MobileComposerPillHeight}",
            SkeinTokens.MobileComposerPillHeight >= 48.dp,
        )
        assertEquals(
            SkeinGeneratedTokens.MobileComposerPillHeight,
            SkeinTokens.MobileComposerPillHeight,
        )
        assertTrue(
            "ProseMaxWidth (${SkeinGeneratedTokens.ProseMaxWidth}) must exceed ComposerMaxWidth (${SkeinGeneratedTokens.ComposerMaxWidth})",
            SkeinGeneratedTokens.ProseMaxWidth > SkeinGeneratedTokens.ComposerMaxWidth,
        )
        assertEquals(
            20.dp,
            SkeinTokens.nestedRadius(SkeinTokens.MobileComposerPillHeight / 2, SkeinTokens.Space1),
        )
    }

    @Test
    fun `compact surfaces and inline action buttons never inflate painted backgrounds to 44dp or 48dp`() {
        val uiRoot = locateRepoPath("apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui")
        val inflatedSizeRegex = Regex("""(?:minHeight|minWidth|min)\s*=\s*(4[4-9]|5[0-6])\.dp|\bheight\(\s*(4[4-9]|5[0-6])\.dp\s*\)""")
        val violations = mutableListOf<LintViolation>()

        uiRoot.walkTopDown()
            .filter { it.isFile && it.extension == "kt" }
            .forEach { file ->
                val lines = file.readLines(Charsets.UTF_8)
                lines.forEachIndexed { idx, line ->
                    if (!line.contains("SkeinCompactSurface(")) return@forEachIndexed
                    val windowEnd = minOf(lines.lastIndex, idx + 24)
                    for (cursor in idx..windowEnd) {
                        if (cursor > idx && lines[cursor].contains("SkeinCompactSurface(")) break
                        val raw = lines[cursor]
                        if (raw.contains("design-lint:allow-card-height")) continue
                        val code = stripInlineLineComment(raw)
                        if (inflatedSizeRegex.containsMatchIn(code)) {
                            violations += LintViolation(
                                file.name,
                                cursor + 1,
                                "SkeinCompactSurface must keep painted background compact (< 44.dp); found '${code.trim()}'",
                            )
                        }
                    }
                }
            }

        assertTrue(
            "Inflated SkeinCompactSurface painted height violations:\n${violations.joinToString("\n")}",
            violations.isEmpty(),
        )

        val artifactsSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/screens/review/ArtifactsPane.kt",
        ).readText(Charsets.UTF_8)
        val chipStart = artifactsSrc.indexOf("private fun ArtifactActionChip(")
        assertTrue("Expected ArtifactActionChip in ArtifactsPane.kt", chipStart >= 0)
        val chipEnd = artifactsSrc.indexOf("\n@Composable", startIndex = chipStart + 1).let {
            if (it >= 0) it else artifactsSrc.length
        }
        val chipBlock = artifactsSrc.substring(chipStart, chipEnd)
        assertTrue(
            "ArtifactActionChip must keep compact height (30.dp) and never inflate painted surface to 44.dp",
            chipBlock.contains("heightIn(min = 30.dp)") && !chipBlock.contains("44.dp"),
        )
        assertTrue(
            "ArtifactsPane search-bar circle actions must stay <= 30.dp (28.dp matching FilesTreePane)",
            !artifactsSrc.contains("size = 34.dp"),
        )

        val toastSrc = locateRepoPath(
            "apps/mobile/shared/src/commonMain/kotlin/io/github/xinghe98/skein/ui/components/SkeinToastHost.kt",
        ).readText(Charsets.UTF_8)
        assertTrue(
            "SkeinToastHost action button must use SkeinCompactSurface instead of Material 3 clickable Surface",
            toastSrc.contains("item.action?.let") && toastSrc.contains("SkeinCompactSurface("),
        )
    }
}
