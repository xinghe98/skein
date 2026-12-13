package io.github.xinghe98.skein

import io.github.xinghe98.skein.bridge.DemoPreviewBridgeClient
import io.github.xinghe98.skein.bridge.LocalProtocolRules
import io.github.xinghe98.skein.platform.sanitizeArtifactFileName
import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.MarkdownTableDto
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.security.InMemoryTokenStore
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.InMemoryAppPreferences
import io.github.xinghe98.skein.state.SkeinAppViewModel
import io.github.xinghe98.skein.state.toUiActions
import io.github.xinghe98.skein.ui.components.AutocompleteKind
import io.github.xinghe98.skein.ui.components.MarkdownBlock
import io.github.xinghe98.skein.ui.components.MarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.MarkdownParser
import io.github.xinghe98.skein.ui.components.detectAutocompleteTrigger
import io.github.xinghe98.skein.ui.components.extractFileMentions
import io.github.xinghe98.skein.ui.components.formatFileMentionToken
import io.github.xinghe98.skein.ui.components.formatFileSizeBytes
import io.github.xinghe98.skein.ui.components.guessMimeTypeForPath
import io.github.xinghe98.skein.ui.components.isImageExtension
import io.github.xinghe98.skein.ui.components.isOfficeDeliverableExtension
import io.github.xinghe98.skein.ui.components.isSpreadsheetExtension
import io.github.xinghe98.skein.ui.components.parseMarkdownLinkTarget
import io.github.xinghe98.skein.ui.components.resolveInlineCodeFileLink
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class OfficeParityTest {

    @Test
    fun `markdown parser parses standalone images and tables cleanly`() {
        val md = """
            # Q4 Revenue Summary

            ![Revenue Chart](charts/q4-revenue.png)

            ![Regional Breakdown](<reports/Q4 Regional 2026.png> "FY26 Chart")

            | Region | Revenue | Growth |
            | :--- | ---: | ---: |
            | APAC | 1,240,000 | +14.2% |
            | EMEA | 980,000 | +9.8% |
        """.trimIndent()

        val blocks = MarkdownParser.parse(md)
        assertEquals(4, blocks.size)
        assertEquals(MarkdownBlock.Heading(1, "Q4 Revenue Summary"), blocks[0])
        assertEquals(MarkdownBlock.Image(alt = "Revenue Chart", url = "charts/q4-revenue.png"), blocks[1])
        assertEquals(MarkdownBlock.Image(alt = "Regional Breakdown", url = "reports/Q4 Regional 2026.png"), blocks[2])
        val table = blocks[3] as MarkdownBlock.Table
        assertEquals(listOf("Region", "Revenue", "Growth"), table.headers)
        assertEquals(2, table.rows.size)
        assertEquals(listOf("APAC", "1,240,000", "+14.2%"), table.rows[0])
    }

    @Test
    fun `markdown links recognize office document spreadsheet pdf and image extensions`() {
        val officePaths = listOf(
            "reports/Q4-Model.xlsx",
            "docs/Board-Brief.docx",
            "slides/FY26-Deck.pptx",
            "exports/Statement.pdf",
            "charts/revenue.png",
            "data/metrics.csv",
            "data/ledger.tsv",
        )
        for (path in officePaths) {
            val inlineLink = resolveInlineCodeFileLink(path)
            assertNotNull("Expected inline code file link for $path", inlineLink)
            assertTrue("Expected office deliverable extension for $path", isOfficeDeliverableExtension(path))
            val target = parseMarkdownLinkTarget(path)
            assertTrue("Expected FileLink target for $path", target is MarkdownLinkTarget.FileLink)
        }

        assertTrue(isSpreadsheetExtension("budget.xlsx"))
        assertTrue(isSpreadsheetExtension("export.csv"))
        assertFalse(isSpreadsheetExtension("main.go"))
        assertTrue(isImageExtension("chart.png"))
        assertTrue(isImageExtension("photo.webp"))
        assertFalse(isImageExtension("deck.pptx"))
        assertEquals(
            "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
            guessMimeTypeForPath("Q4.xlsx"),
        )
        assertEquals("application/pdf", guessMimeTypeForPath("report.pdf"))
        assertEquals("512 B", formatFileSizeBytes(512L))
        assertEquals("1.5 KB", formatFileSizeBytes(1536L))
    }

    @Test
    fun `composer quoted file mentions handle spaces cleanly`() {
        val trigger = detectAutocompleteTrigger("""Compare @"Q4 Budget""")
        assertEquals(AutocompleteKind.FILES, trigger.kind)
        assertEquals("Q4 Budget", trigger.query)
        assertEquals(8, trigger.tokenStart)

        assertEquals("""@"reports/Q4 Budget 2026.xlsx"""", formatFileMentionToken("reports/Q4 Budget 2026.xlsx"))
        assertEquals("@reports/summary.csv", formatFileMentionToken("reports/summary.csv"))

        val extracted = extractFileMentions(
            """Review @"reports/Q4 Budget 2026.xlsx" and @docs/notes.docx with @"charts/Q4 Margin.png".""",
        )
        assertEquals(
            listOf("reports/Q4 Budget 2026.xlsx", "docs/notes.docx", "charts/Q4 Margin.png"),
            extracted,
        )
    }

    @Test
    fun `sanitizeArtifactFileName strips traversal and preserves safe filenames`() {
        assertEquals("Q4-Model.xlsx", sanitizeArtifactFileName("../../reports/Q4-Model.xlsx"))
        assertEquals("artifact.bin", sanitizeArtifactFileName("   "))
        assertFalse(sanitizeArtifactFileName("bad:name*?.pdf").contains(':'))
        assertFalse(sanitizeArtifactFileName("bad:name*?.pdf").contains('*'))
    }

    @Test
    fun `local protocol rules provide TSV CSV plain text outline and git vs folder workspace diff ordering`() {
        val table = MarkdownTableDto(
            headers = listOf("Region", "Q4 Revenue"),
            rows = listOf(
                listOf("APAC", "1,240,000"),
                listOf("EMEA", "980,000"),
            ),
        )
        val tsv = LocalProtocolRules.formatMarkdownTableTSV(table)
        assertTrue(tsv.contains("Region\tQ4 Revenue"))
        assertTrue(tsv.contains("APAC\t1,240,000"))

        val csvWithBom = LocalProtocolRules.formatMarkdownTableCSV(table, withBom = true)
        assertTrue(csvWithBom.startsWith("\uFEFF"))
        assertTrue(csvWithBom.contains("\"1,240,000\""))

        val md = """
            # Executive Summary
            Revenue grew **11.8%** in `Q4`.
            ## Regional Breakdown
            - APAC led growth.
            ### Risks
            Watch FX rates.
        """.trimIndent()
        val plain = LocalProtocolRules.stripMarkdownToPlainText(md)
        assertFalse(plain.contains("**"))
        assertFalse(plain.contains("##"))
        assertTrue(plain.contains("Executive Summary"))
        assertTrue(plain.contains("11.8%"))

        val outline = LocalProtocolRules.extractMarkdownOutline(md)
        assertEquals(3, outline.size)
        assertEquals(1, outline[0].level)
        assertEquals("Executive Summary", outline[0].title)
        assertEquals(2, outline[1].level)
        assertEquals(3, outline[2].level)

        val stats = listOf(
            DiffFileStat(path = "src/gen_report.py", status = "M", additions = 20, deletions = 5),
            DiffFileStat(
                path = "reports/Q4-Revenue.xlsx",
                status = "M",
                binary = true,
                sizeBytes = 42_000L,
                category = ProtocolConstants.ARTIFACT_CATEGORY_SPREADSHEET,
            ),
            DiffFileStat(path = "go.sum", status = "M", additions = 2, deletions = 2),
        )
        val folderOrdered = LocalProtocolRules.orderDiffFilesForWorkspace(
            stats,
            ProtocolConstants.DIFF_ORDER_SMART,
            ProtocolConstants.WORKSPACE_KIND_FOLDER,
        )
        assertEquals("reports/Q4-Revenue.xlsx", folderOrdered.first().stat.path)
        assertEquals(ProtocolConstants.DIFF_IMPORTANCE_CORE, folderOrdered.first().importance)

        val gitOrdered = LocalProtocolRules.orderDiffFilesForWorkspace(
            stats,
            ProtocolConstants.DIFF_ORDER_SMART,
            ProtocolConstants.WORKSPACE_KIND_GIT,
        )
        assertEquals("src/gen_report.py", gitOrdered.first().stat.path)
        assertEquals(ProtocolConstants.DIFF_IMPORTANCE_CORE, gitOrdered.first().importance)
    }

    @Test
    fun `viewModel office actions work end to end against DemoPreviewBridgeClient`() = runTest {
        val dispatcher = UnconfinedTestDispatcher(testScheduler)
        val vm = SkeinAppViewModel(
            tokenStore = InMemoryTokenStore(),
            preferences = InMemoryAppPreferences(demoMode = true),
            liveClientFactory = { DemoPreviewBridgeClient() },
            demoClientFactory = { DemoPreviewBridgeClient() },
            scope = CoroutineScope(SupervisorJob() + dispatcher),
        )
        try {
            val actions = vm.toUiActions()
            val initial = vm.uiState.value
            val hostId = initial.hosts.first().host.id
            val project = initial.projects.first()

            // 1. Project workspace kind defaults automatically from Git detection
            assertTrue(project.isGit)
            assertEquals(ProtocolConstants.WORKSPACE_KIND_GIT, project.effectiveWorkspaceKind)

            // 2. Load workspace artifacts
            actions.onLoadWorkspaceArtifacts(hostId, project.id, "", "", "")
            val artifacts = vm.uiState.value.artifactsForWorkspace(hostId, project.id, "")
            assertNotNull(artifacts)
            assertTrue("Expected demo office artifacts", artifacts!!.artifacts.isNotEmpty())

            // 3. Preview spreadsheet & switch sheet
            actions.onPreviewWorkspaceTable(hostId, project.id, "", "reports/Q4-Revenue-Model.xlsx", "", 0)
            val preview1 = vm.uiState.value.activeTablePreview
            assertNotNull(preview1)
            assertEquals("Executive Summary", preview1!!.activeSheet)
            assertTrue(preview1.headers.isNotEmpty())
            assertTrue(preview1.rows.isNotEmpty())

            actions.onPreviewWorkspaceTable(hostId, project.id, "", "reports/Q4-Revenue-Model.xlsx", "Regional Breakdown", 0)
            val preview2 = vm.uiState.value.activeTablePreview
            assertNotNull(preview2)
            assertEquals("Regional Breakdown", preview2!!.activeSheet)
            actions.onClearTablePreview()
            assertNull(vm.uiState.value.activeTablePreview)

            // 4. Load backups & restore
            actions.onLoadWorkspaceBackups(hostId, project.id, "", "")
            val backups = vm.uiState.value.backupsForWorkspace(hostId, project.id, "")
            assertTrue("Expected demo workspace backups", backups.isNotEmpty())
            actions.onRestoreWorkspaceBackup(hostId, project.id, "", backups.first().id)

            // 5. Project memory upsert + delete
            actions.onUpsertProjectMemory(hostId, project.id, "template", "q4_style", "Use tabular numerals and USD")
            val afterUpsert = vm.uiState.value.memoriesByProject[project.id].orEmpty()
            assertTrue(afterUpsert.any { it.scope == "template" && it.key == "q4_style" })
            actions.onDeleteProjectMemory(hostId, project.id, "template", "q4_style")
            val afterDelete = vm.uiState.value.memoriesByProject[project.id].orEmpty()
            assertFalse(afterDelete.any { it.scope == "template" && it.key == "q4_style" })

            // 6. Probe office toolchain
            actions.onProbeOfficeToolchain(hostId, true)
            val report = vm.uiState.value.officeToolchainByHost[hostId]
            assertNotNull(report)
            assertTrue(report!!.pythonAvailable)
            assertTrue(report.tools.any { it.name == "openpyxl" && it.available })

            // 7. Wide reading toggle + Layer 1 action helpers
            assertFalse(vm.uiState.value.wideReadingMode)
            actions.onToggleWideReading()
            assertTrue(vm.uiState.value.wideReadingMode)
            val mixedStats = listOf(
                DiffFileStat(path = "scripts/gen_report.py", status = "M", additions = 20, deletions = 5),
                DiffFileStat(
                    path = "deck.pptx",
                    status = "M",
                    binary = true,
                    category = ProtocolConstants.ARTIFACT_CATEGORY_PRESENTATION,
                ),
            )
            val folderOrdered = actions.onOrderDiffFilesForWorkspace(
                mixedStats,
                DiffOrderMode.SMART,
                ProtocolConstants.WORKSPACE_KIND_FOLDER,
            )
            assertEquals("deck.pptx", folderOrdered.first().stat.path)
            val gitOrdered = actions.onOrderDiffFilesForWorkspace(
                mixedStats,
                DiffOrderMode.SMART,
                ProtocolConstants.WORKSPACE_KIND_GIT,
            )
            assertEquals("scripts/gen_report.py", gitOrdered.first().stat.path)
        } finally {
            vm.close()
        }
    }
}
