package io.github.xinghe98.skein

import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.SkeinStringCatalog
import io.github.xinghe98.skein.platform.IsoTimeParser
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RelativeAgeBucket
import io.github.xinghe98.skein.protocol.RelativeAgeUnit
import io.github.xinghe98.skein.protocol.Session
import io.github.xinghe98.skein.protocol.SessionDigest
import io.github.xinghe98.skein.protocol.SidebarTrailingKind
import io.github.xinghe98.skein.protocol.ProtocolJson
import io.github.xinghe98.skein.protocol.computeRelativeAgeBucket
import io.github.xinghe98.skein.protocol.effectiveSessionCompletedAtIso
import io.github.xinghe98.skein.protocol.resolveSessionTrailingKind
import io.github.xinghe98.skein.ui.screens.formatSessionCompletedAge
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class SidebarTrailingStatusParityTest {

    @Test
    fun `resolveSessionTrailingKind matches Go Layer 1 priority matrix`() {
        data class Case(
            val name: String,
            val status: String,
            val isRunning: Boolean = false,
            val hasPendingApproval: Boolean = false,
            val isQuestionApproval: Boolean = false,
            val subagentNeedsApproval: Boolean = false,
            val activeSubagentCount: Int = 0,
            val unread: Boolean = false,
            val archived: Boolean = false,
            val want: SidebarTrailingKind,
        )

        val cases = listOf(
            Case(
                name = "archived hides all trailing indicators",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                hasPendingApproval = true,
                unread = true,
                archived = true,
                want = SidebarTrailingKind.NONE,
            ),
            Case(
                name = "question approval beats unread and running",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                hasPendingApproval = true,
                isQuestionApproval = true,
                unread = true,
                want = SidebarTrailingKind.APPROVAL_QUESTION,
            ),
            Case(
                name = "command approval maps to circular approval icon",
                status = ProtocolConstants.SESSION_WAITING_APPROVAL,
                hasPendingApproval = true,
                isQuestionApproval = false,
                unread = false,
                want = SidebarTrailingKind.APPROVAL,
            ),
            Case(
                name = "subagent waiting approval rolls up to circular approval icon",
                status = ProtocolConstants.SESSION_IDLE,
                subagentNeedsApproval = true,
                activeSubagentCount = 1,
                want = SidebarTrailingKind.APPROVAL,
            ),
            Case(
                name = "error session maps to ERROR",
                status = ProtocolConstants.SESSION_ERROR,
                unread = true,
                want = SidebarTrailingKind.ERROR,
            ),
            Case(
                name = "running session maps to WORKING",
                status = ProtocolConstants.SESSION_RUNNING,
                isRunning = true,
                unread = true,
                want = SidebarTrailingKind.WORKING,
            ),
            Case(
                name = "active subagent on idle session maps to SUBAGENT_WORKING",
                status = ProtocolConstants.SESSION_IDLE,
                activeSubagentCount = 2,
                want = SidebarTrailingKind.SUBAGENT_WORKING,
            ),
            Case(
                name = "stopped session maps to SLEEPING",
                status = ProtocolConstants.SESSION_STOPPED,
                unread = true,
                want = SidebarTrailingKind.SLEEPING,
            ),
            Case(
                name = "idle unread session keeps circular checkmark",
                status = ProtocolConstants.SESSION_IDLE,
                unread = true,
                want = SidebarTrailingKind.UNREAD_DONE,
            ),
            Case(
                name = "idle read session shows completed relative age",
                status = ProtocolConstants.SESSION_IDLE,
                unread = false,
                want = SidebarTrailingKind.COMPLETED_AGE,
            ),
        )

        for (tc in cases) {
            val got = resolveSessionTrailingKind(
                status = tc.status,
                isRunning = tc.isRunning,
                hasPendingApproval = tc.hasPendingApproval,
                isQuestionApproval = tc.isQuestionApproval,
                subagentNeedsApproval = tc.subagentNeedsApproval,
                activeSubagentCount = tc.activeSubagentCount,
                unread = tc.unread,
                archived = tc.archived,
            )
            assertEquals(tc.name, tc.want, got)
        }
    }

    @Test
    fun `effectiveSessionCompletedAtIso and formatSessionCompletedAge match Desktop across en-US and zh-CN`() {
        val nowMs = IsoTimeParser.parseEpochMillis("2026-12-19T15:30:00.000Z")!!
        val secMs = 1_000L
        val minMs = 60_000L
        val hourMs = 3_600_000L
        val dayMs = 86_400_000L

        val completedIso = IsoTimeParser.formatEpochMillis(nowMs - 5L * hourMs)
        val updatedIso = IsoTimeParser.formatEpochMillis(nowMs - 5L * secMs)
        val createdIso = IsoTimeParser.formatEpochMillis(nowMs - 5L * dayMs)

        // LastCompletedAt wins over newer UpdatedAt (e.g., rename/model change)
        assertEquals(
            completedIso,
            effectiveSessionCompletedAtIso(
                Session(id = "s1", lastCompletedAt = completedIso, updatedAt = updatedIso, createdAt = createdIso),
            ),
        )
        // Digest LastCompletedAt used when Session lacks it
        assertEquals(
            completedIso,
            effectiveSessionCompletedAtIso(
                Session(id = "s1", lastCompletedAt = null, updatedAt = updatedIso, createdAt = createdIso),
                SessionDigest(sessionId = "s1", lastCompletedAt = completedIso, updatedAt = updatedIso),
            ),
        )
        // Fallback to UpdatedAt when never completed / legacy daemon
        assertEquals(
            updatedIso,
            effectiveSessionCompletedAtIso(
                Session(id = "s1", lastCompletedAt = null, updatedAt = updatedIso, createdAt = createdIso),
            ),
        )
        // Fallback to CreatedAt when both LastCompletedAt and UpdatedAt missing
        assertEquals(
            createdIso,
            effectiveSessionCompletedAtIso(
                Session(id = "s1", lastCompletedAt = null, updatedAt = "", createdAt = createdIso),
            ),
        )

        val formatCases = listOf(
            Triple(IsoTimeParser.formatEpochMillis(nowMs + 3L * secMs), "now", "刚刚"),
            Triple(IsoTimeParser.formatEpochMillis(nowMs), "now", "刚刚"),
            Triple("2026-12-19T15:29:59.500Z", "now", "刚刚"),
            Triple(IsoTimeParser.formatEpochMillis(nowMs - 5L * secMs), "5s ago", "5s前"),
            Triple(IsoTimeParser.formatEpochMillis(nowMs - 59L * secMs), "59s ago", "59s前"),
            Triple(IsoTimeParser.formatEpochMillis(nowMs - 1L * minMs), "1m ago", "1m前"),
            Triple(IsoTimeParser.formatEpochMillis(nowMs - 5L * minMs), "5m ago", "5m前"),
            Triple(IsoTimeParser.formatEpochMillis(nowMs - 5L * hourMs), "5h ago", "5h前"),
            Triple(IsoTimeParser.formatEpochMillis(nowMs - 5L * dayMs), "5d ago", "5d前"),
        )
        for ((iso, wantEn, wantZh) in formatCases) {
            assertEquals("en-US for $iso", wantEn, formatSessionCompletedAge(iso, nowMs, "en-US"))
            assertEquals("zh-CN for $iso", wantZh, formatSessionCompletedAge(iso, nowMs, "zh-CN"))
        }

        assertEquals(RelativeAgeBucket(RelativeAgeUnit.NONE, 0), computeRelativeAgeBucket(null, nowMs))
        assertEquals(RelativeAgeBucket(RelativeAgeUnit.NONE, 0), computeRelativeAgeBucket("", nowMs))
        assertEquals(RelativeAgeBucket(RelativeAgeUnit.NONE, 0), computeRelativeAgeBucket("0001-01-01T00:00:00Z", nowMs))
        assertEquals("", formatSessionCompletedAge(null, nowMs, "en-US"))
        assertEquals("", formatSessionCompletedAge("invalid-ts", nowMs, "zh-CN"))
    }

    @Test
    fun `Session and SessionDigest decode last_completed_at cleanly and tolerate legacy omission`() {
        val withTs = ProtocolJson.decodeFromString<Session>(
            """{"id":"s1","project_id":"p1","title":"T","harness":"codex","status":"idle","updated_at":"2026-12-19T15:30:00Z","last_completed_at":"2026-12-19T10:30:00Z"}""",
        )
        assertEquals("2026-12-19T10:30:00Z", withTs.lastCompletedAt)

        val legacy = ProtocolJson.decodeFromString<Session>(
            """{"id":"s2","project_id":"p1","title":"T","harness":"codex","status":"idle","updated_at":"2026-12-19T15:30:00Z"}""",
        )
        assertNull(legacy.lastCompletedAt)

        val digest = ProtocolJson.decodeFromString<SessionDigest>(
            """{"session_id":"s1","status":"idle","updated_at":"2026-12-19T15:30:00Z","last_completed_at":"2026-12-19T10:30:00Z"}""",
        )
        assertEquals("2026-12-19T10:30:00Z", digest.lastCompletedAt)

        // Bilingual catalog sanity
        assertEquals("now", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_completed_age_just_now))
        assertEquals("刚刚", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_completed_age_just_now))
        assertEquals("5s ago", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_completed_age_seconds, 5))
        assertEquals("5s前", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_completed_age_seconds, 5))
        assertEquals("5h ago", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_completed_age_hours, 5))
        assertEquals("5h前", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_completed_age_hours, 5))
        assertEquals("5d ago", SkeinStringCatalog.resolve("en-US", SkeinStr.sidebar_completed_age_days, 5))
        assertEquals("5d前", SkeinStringCatalog.resolve("zh-CN", SkeinStr.sidebar_completed_age_days, 5))
    }
}
