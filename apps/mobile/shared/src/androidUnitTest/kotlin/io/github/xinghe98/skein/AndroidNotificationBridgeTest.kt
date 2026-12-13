package io.github.xinghe98.skein

import android.content.SharedPreferences
import io.github.xinghe98.skein.bridge.AndroidAlertNotificationPoster
import io.github.xinghe98.skein.bridge.AndroidAlertNotificationSpec
import io.github.xinghe98.skein.bridge.AndroidAlertSummarySpec
import io.github.xinghe98.skein.bridge.AndroidFluidCloudNotifier
import io.github.xinghe98.skein.bridge.AndroidNotificationBridge
import io.github.xinghe98.skein.bridge.AndroidPushTokenStore
import io.github.xinghe98.skein.bridge.MobileNotificationEvent
import io.github.xinghe98.skein.bridge.MobileNotificationKind
import io.github.xinghe98.skein.bridge.MobileNotificationPrefs
import io.github.xinghe98.skein.bridge.PlatformPushTokens
import io.github.xinghe98.skein.bridge.parseRemotePushPayload
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.shared.R
import io.github.xinghe98.skein.state.SharedPreferencesAppPreferences
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.util.concurrent.ConcurrentHashMap

class AndroidNotificationBridgeTest {

    private class RecordingPoster : AndroidAlertNotificationPoster {
        val posted = mutableListOf<AndroidAlertNotificationSpec>()
        val summaries = mutableListOf<AndroidAlertSummarySpec>()
        val cancelledIds = mutableListOf<Int>()
        val badgeCounts = mutableListOf<Int>()

        override fun post(spec: AndroidAlertNotificationSpec) {
            posted += spec
        }

        override fun postSummary(summary: AndroidAlertSummarySpec) {
            summaries += summary
        }

        override fun cancel(notificationId: Int) {
            cancelledIds += notificationId
        }

        override fun updateBadgeCount(count: Int) {
            badgeCounts += count
        }
    }

    private class FakeSharedPreferences : SharedPreferences {
        private val data = ConcurrentHashMap<String, Any>()

        override fun getAll(): MutableMap<String, *> = HashMap(data)
        override fun getString(key: String?, defValue: String?): String? =
            (data[key] as? String) ?: defValue

        @Suppress("UNCHECKED_CAST")
        override fun getStringSet(key: String?, defValues: MutableSet<String>?): MutableSet<String>? =
            (data[key] as? Set<String>)?.toMutableSet() ?: defValues

        override fun getInt(key: String?, defValue: Int): Int = (data[key] as? Int) ?: defValue
        override fun getLong(key: String?, defValue: Long): Long = (data[key] as? Long) ?: defValue
        override fun getFloat(key: String?, defValue: Float): Float = (data[key] as? Float) ?: defValue
        override fun getBoolean(key: String?, defValue: Boolean): Boolean =
            (data[key] as? Boolean) ?: defValue

        override fun contains(key: String?): Boolean = key != null && data.containsKey(key)
        override fun edit(): SharedPreferences.Editor = EditorImpl()
        override fun registerOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
        override fun unregisterOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit

        private inner class EditorImpl : SharedPreferences.Editor {
            private val pending = LinkedHashMap<String, Any?>()
            private var clearAll = false

            override fun putString(key: String?, value: String?): SharedPreferences.Editor {
                if (key != null) pending[key] = value
                return this
            }

            override fun putStringSet(key: String?, values: MutableSet<String>?): SharedPreferences.Editor {
                if (key != null) pending[key] = values?.toSet()
                return this
            }

            override fun putInt(key: String?, value: Int): SharedPreferences.Editor {
                if (key != null) pending[key] = value
                return this
            }

            override fun putLong(key: String?, value: Long): SharedPreferences.Editor {
                if (key != null) pending[key] = value
                return this
            }

            override fun putFloat(key: String?, value: Float): SharedPreferences.Editor {
                if (key != null) pending[key] = value
                return this
            }

            override fun putBoolean(key: String?, value: Boolean): SharedPreferences.Editor {
                if (key != null) pending[key] = value
                return this
            }

            override fun remove(key: String?): SharedPreferences.Editor {
                if (key != null) pending[key] = null
                return this
            }

            override fun clear(): SharedPreferences.Editor {
                clearAll = true
                return this
            }

            override fun commit(): Boolean {
                apply()
                return true
            }

            override fun apply() {
                if (clearAll) data.clear()
                pending.forEach { (k, v) ->
                    if (v == null) data.remove(k) else data[k] = v
                }
            }
        }
    }

    @Test
    fun `channel selection routes alert kinds to CHANNEL_ALERTS and DONE to CHANNEL_COMPLETION`() {
        val poster = RecordingPoster()
        val bridge = AndroidNotificationBridge(poster)

        val alertKinds = listOf(
            MobileNotificationKind.APPROVAL,
            MobileNotificationKind.INPUT,
            MobileNotificationKind.ERROR,
            MobileNotificationKind.PEER_ALERT,
            MobileNotificationKind.SECURITY_ALERT,
        )

        alertKinds.forEachIndexed { index, kind ->
            bridge.notify(
                MobileNotificationEvent(
                    id = "ev-alert-$index",
                    kind = kind,
                    title = "Alert $index",
                    body = "Body $index",
                    sessionId = "sess-$index",
                ),
            )
            val posted = poster.posted.last()
            assertEquals(
                "Kind $kind must use CHANNEL_ALERTS",
                AndroidNotificationBridge.CHANNEL_ALERTS,
                posted.channelId,
            )
            assertTrue(
                "Alert notification ID ${posted.notificationId} must be in 74100..74999",
                posted.notificationId in AndroidNotificationBridge.ALERT_ID_MIN..AndroidNotificationBridge.ALERT_ID_MAX,
            )
            assertNotEquals(AndroidFluidCloudNotifier.NOTIFICATION_ID, posted.notificationId)
            assertNotEquals(AndroidNotificationBridge.SUMMARY_NOTIFICATION_ID, posted.notificationId)
        }

        bridge.notify(
            MobileNotificationEvent(
                id = "ev-done-1",
                kind = MobileNotificationKind.DONE,
                title = "Build complete",
                body = "All tests passed",
                sessionId = "sess-done",
            ),
        )
        val doneSpec = poster.posted.last()
        assertEquals(AndroidNotificationBridge.CHANNEL_COMPLETION, doneSpec.channelId)
        assertEquals(R.color.live_activity_done, doneSpec.accentColorRes)
    }

    @Test
    fun `vibration preference deep link routing accent colors and EN-ZH action labels map accurately`() {
        val poster = RecordingPoster()
        val bridge = AndroidNotificationBridge(poster)

        bridge.notify(
            MobileNotificationEvent(
                id = "ev-appr-en",
                kind = MobileNotificationKind.APPROVAL,
                title = "Approve push",
                body = "git push --force",
                sessionId = "s-1",
                projectName = "skein",
                hostName = "devbox",
                deepLinkUri = "skein://approvals",
                vibrate = true,
                badgeCount = 3,
                locale = "en-US",
            ),
        )
        val apprEn = poster.posted.last()
        assertTrue(apprEn.vibrate)
        assertEquals("Approve", apprEn.actionLabel)
        assertEquals("skein://approvals", apprEn.deepLinkUri)
        assertEquals("skein · devbox", apprEn.subText)
        assertEquals(R.color.live_activity_attention, apprEn.accentColorRes)
        assertEquals(3, apprEn.badgeCount)

        bridge.notify(
            MobileNotificationEvent(
                id = "ev-input-zh",
                kind = MobileNotificationKind.INPUT,
                title = "请确认发布分支",
                body = "选择 main 或 release",
                sessionId = "s/2 space",
                deepLinkUri = "https://untrusted.example/phish",
                vibrate = false,
                locale = "zh-CN",
            ),
        )
        val inputZh = poster.posted.last()
        assertFalse(inputZh.vibrate)
        assertEquals("回复", inputZh.actionLabel)
        assertEquals("skein://session/s%2F2%20space", inputZh.deepLinkUri)
        assertEquals(R.color.live_activity_input, inputZh.accentColorRes)

        bridge.notify(
            MobileNotificationEvent(
                id = "ev-appr-zh",
                kind = MobileNotificationKind.APPROVAL,
                title = "需要审批",
                body = "部署生产环境",
                sessionId = "s-3",
                deepLinkUri = "",
                locale = "zh-CN",
            ),
        )
        assertEquals("审批", poster.posted.last().actionLabel)
        assertEquals("skein://approvals", poster.posted.last().deepLinkUri)

        bridge.notify(
            MobileNotificationEvent(
                id = "ev-sec-en",
                kind = MobileNotificationKind.SECURITY_ALERT,
                title = "Certificate changed",
                body = "Host fingerprint mismatch",
                deepLinkUri = "intent://evil",
                locale = "en-US",
            ),
        )
        val sec = poster.posted.last()
        assertEquals("Open", sec.actionLabel)
        assertEquals("skein://hosts", sec.deepLinkUri)
        assertEquals(R.color.live_activity_failed, sec.accentColorRes)

        bridge.notify(
            MobileNotificationEvent(
                id = "ev-done-zh",
                kind = MobileNotificationKind.DONE,
                title = "构建完成",
                body = "测试全部通过",
                sessionId = "s-done",
                deepLinkUri = "skein://session/s-done",
                locale = "zh-CN",
            ),
        )
        assertEquals("打开", poster.posted.last().actionLabel)
        assertEquals("skein://session/s-done", poster.posted.last().deepLinkUri)
    }

    @Test
    fun `group summary emits at 2 active alerts updates on partial cancel and removes at 1 or 0`() {
        val poster = RecordingPoster()
        val bridge = AndroidNotificationBridge(poster)

        // 1st alert -> no group summary yet
        bridge.notify(
            MobileNotificationEvent(
                id = "a1",
                kind = MobileNotificationKind.APPROVAL,
                title = "Approve build",
                body = "Run deploy script",
                sessionId = "sess-a",
                locale = "en-US",
            ),
        )
        assertEquals(1, poster.posted.size)
        assertEquals(0, poster.summaries.size)
        val id1 = poster.posted[0].notificationId

        // 2nd alert -> emits group summary with 2 alerts
        bridge.notify(
            MobileNotificationEvent(
                id = "a2",
                kind = MobileNotificationKind.DONE,
                title = "Tests finished",
                body = "All green",
                sessionId = "sess-b",
                locale = "en-US",
            ),
        )
        assertEquals(2, poster.posted.size)
        assertEquals(1, poster.summaries.size)
        val summary1 = poster.summaries.last()
        assertEquals(AndroidNotificationBridge.SUMMARY_NOTIFICATION_ID, summary1.notificationId)
        assertEquals(AndroidNotificationBridge.CHANNEL_ALERTS, summary1.channelId)
        assertEquals(2, summary1.activeCount)
        assertEquals("Skein · 2 alerts", summary1.title)
        assertEquals("skein://approvals", summary1.deepLinkUri)

        // 3rd alert -> updates group summary with 3 alerts
        bridge.notify(
            MobileNotificationEvent(
                id = "a3",
                kind = MobileNotificationKind.INPUT,
                title = "Answer question",
                body = "Pick target",
                sessionId = "sess-b",
                locale = "zh-CN",
            ),
        )
        assertEquals(2, poster.summaries.size)
        assertEquals(3, poster.summaries.last().activeCount)
        assertEquals("Skein · 3 条提醒", poster.summaries.last().title)

        // Cancel approvals -> removes a1; 2 remain (a2 + a3), so summary stays and updates!
        bridge.cancelApprovals()
        assertTrue(id1 in poster.cancelledIds)
        assertFalse(AndroidNotificationBridge.SUMMARY_NOTIFICATION_ID in poster.cancelledIds)
        assertEquals(3, poster.summaries.size)
        assertEquals(2, poster.summaries.last().activeCount)
        assertEquals("skein://sessions", poster.summaries.last().deepLinkUri)

        // Cancel sess-b -> removes a2 and a3; 0 remain, so summary MUST be cancelled!
        bridge.cancelForSession("sess-b")
        assertTrue(AndroidNotificationBridge.SUMMARY_NOTIFICATION_ID in poster.cancelledIds)
        assertEquals(3, poster.posted.size)
        assertFalse(
            "Alert cancellation must never cancel Live Activity ID",
            AndroidFluidCloudNotifier.NOTIFICATION_ID in poster.cancelledIds,
        )
    }

    @Test
    fun `clearAll cancels all active alerts and summary without touching Live Activity ID`() {
        val poster = RecordingPoster()
        val bridge = AndroidNotificationBridge(poster)

        bridge.notify(
            MobileNotificationEvent(
                id = "clear-1",
                kind = MobileNotificationKind.DONE,
                title = "Done 1",
                body = "Ok",
                sessionId = "s-1",
            ),
        )
        bridge.notify(
            MobileNotificationEvent(
                id = "clear-2",
                kind = MobileNotificationKind.ERROR,
                title = "Error 2",
                body = "Boom",
                sessionId = "s-2",
            ),
        )
        val id1 = poster.posted[0].notificationId
        val id2 = poster.posted[1].notificationId

        bridge.updateBadgeCount(4)
        assertEquals(listOf(4), poster.badgeCounts)

        bridge.clearAll()
        assertTrue(id1 in poster.cancelledIds)
        assertTrue(id2 in poster.cancelledIds)
        assertTrue(AndroidNotificationBridge.SUMMARY_NOTIFICATION_ID in poster.cancelledIds)
        assertFalse(AndroidFluidCloudNotifier.NOTIFICATION_ID in poster.cancelledIds)
    }

    @Test
    fun `parseRemotePushPayload handles flat JSON nested FCM envelopes sanitization and fallback routing`() {
        // 1. Nested FCM envelope emitted by skeind PushDispatcher
        val nestedFcmJson = """
            {
              "notification": {
                "title": "Fallback Title",
                "body": "Fallback Body"
              },
              "data": {
                "skein_event": "approval",
                "session_id": "sess-42",
                "host_id": "host-studio",
                "deep_link": "skein://approvals",
                "boundary": "destructive_git",
                "seq": "99",
                "title": "Approval needed · skein",
                "body": "Review risky command"
              }
            }
        """.trimIndent()
        val parsedFcm = parseRemotePushPayload(nestedFcmJson, defaultLocale = "en-US")
        assertNotNull(parsedFcm)
        assertEquals(MobileNotificationKind.APPROVAL, parsedFcm!!.kind)
        assertEquals("Approval needed · skein", parsedFcm.title)
        assertEquals("Review risky command", parsedFcm.body)
        assertEquals("sess-42", parsedFcm.sessionId)
        assertEquals("host-studio", parsedFcm.hostId)
        assertEquals("destructive_git", parsedFcm.boundary)
        assertEquals("skein://approvals", parsedFcm.deepLinkUri)
        assertEquals("push:approval:sess-42:99", parsedFcm.id)

        // 2. Flat payload with malicious deep_link and control chars gets sanitized & safely routed
        val untrustedDeepLinkJson = """
            {
              "skein_event": "input",
              "session_id": "sess-q/1",
              "host_id": "host-1",
              "title": "Agent\n\tquestion\u0007",
              "body": "Choose\r\noption   A",
              "deep_link": "https://evil.example/redirect"
            }
        """.trimIndent()
        val sanitized = parseRemotePushPayload(untrustedDeepLinkJson, defaultLocale = "en-US")
        assertNotNull(sanitized)
        assertEquals(MobileNotificationKind.INPUT, sanitized!!.kind)
        assertEquals("Agent question", sanitized.title)
        assertEquals("Choose option A", sanitized.body)
        assertEquals("skein://session/sess-q%2F1", sanitized.deepLinkUri)

        // 3. Minimal payload with missing title/body falls back to localized strings
        val minimalZh = parseRemotePushPayload(
            rawJson = """{"skein_event":"peer_alert","session_id":"sess-peer"}""",
            defaultLocale = "zh-CN",
        )
        assertNotNull(minimalZh)
        assertEquals(MobileNotificationKind.PEER_ALERT, minimalZh!!.kind)
        assertEquals("协同提醒", minimalZh.title)
        assertTrue(minimalZh.body.isNotBlank())
        assertEquals("skein://session/sess-peer", minimalZh.deepLinkUri)

        // 4. Malformed or empty payloads return null
        assertNull(parseRemotePushPayload(""))
        assertNull(parseRemotePushPayload("not-json"))
        assertNull(parseRemotePushPayload("{}"))
        assertNull(parseRemotePushPayload("""{"unrelated":"value"}"""))
    }

    @Test
    fun `SharedPreferencesAppPreferences and AndroidPushTokenStore persist notification prefs deviceId and tokens`() {
        val appPrefsStore = SharedPreferencesAppPreferences(FakeSharedPreferences())

        // Default notification prefs all enabled
        assertEquals(MobileNotificationPrefs(), appPrefsStore.getNotificationPrefs())

        val custom = MobileNotificationPrefs(
            enabled = true,
            onApproval = true,
            onInput = false,
            onDone = false,
            onError = true,
            onPeerAlert = false,
            onlyWhenBackground = false,
            vibrate = false,
            remotePushEnabled = false,
        )
        appPrefsStore.setNotificationPrefs(custom)
        assertEquals(custom, appPrefsStore.getNotificationPrefs())

        // Device ID is generated once and remains stable across reads
        val firstId = appPrefsStore.getOrCreateDeviceId()
        val secondId = appPrefsStore.getOrCreateDeviceId()
        assertTrue(firstId.isNotBlank())
        assertEquals(firstId, secondId)

        // Push token store round-trips and clears cleanly
        val tokenStore = AndroidPushTokenStore(FakeSharedPreferences())
        assertFalse(tokenStore.load().hasAnyToken)

        tokenStore.saveAlertToken(
            platform = ProtocolConstants.PUSH_PLATFORM_FCM,
            token = "fcm-token-abc-123",
            environment = ProtocolConstants.PUSH_ENV_PRODUCTION,
            topic = "io.github.xinghe98.skein",
        )
        val loaded = tokenStore.load()
        assertEquals(
            PlatformPushTokens(
                platform = ProtocolConstants.PUSH_PLATFORM_FCM,
                alertToken = "fcm-token-abc-123",
                environment = ProtocolConstants.PUSH_ENV_PRODUCTION,
                topic = "io.github.xinghe98.skein",
            ),
            loaded,
        )

        tokenStore.clear()
        assertFalse(tokenStore.load().hasAnyToken)
    }
}
