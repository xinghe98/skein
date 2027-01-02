package io.github.xinghe98.skein

import android.content.SharedPreferences
import io.github.xinghe98.skein.audio.NotificationSoundPrefs
import io.github.xinghe98.skein.bridge.AndroidLiveActivityBridge
import io.github.xinghe98.skein.bridge.AndroidLiveActivityCardModel
import io.github.xinghe98.skein.bridge.AndroidLiveActivityPhase
import io.github.xinghe98.skein.bridge.AndroidLiveActivityRenderer
import io.github.xinghe98.skein.bridge.AndroidLiveActivityRow
import io.github.xinghe98.skein.bridge.buildAndroidLiveActivityCardModel
import io.github.xinghe98.skein.bridge.dispatchLiveActivityModelToHost
import io.github.xinghe98.skein.platform.MAX_CLIPBOARD_CHARS
import io.github.xinghe98.skein.platform.MAX_DECODE_BYTES
import io.github.xinghe98.skein.platform.MAX_DECODE_DIMENSION_PX
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import io.github.xinghe98.skein.platform.clampClipboardText
import io.github.xinghe98.skein.platform.computeBitmapInSampleSize
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.LiveActivityRowDto
import io.github.xinghe98.skein.protocol.LiveActivitySnapshotDto
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.SessionGroupMode
import io.github.xinghe98.skein.protocol.SessionSortOrder
import io.github.xinghe98.skein.security.KeystoreTokenStore
import io.github.xinghe98.skein.state.AppLanguage
import io.github.xinghe98.skein.state.ApprovalPolicyMode
import io.github.xinghe98.skein.state.DiffOrderMode
import io.github.xinghe98.skein.state.SharedPreferencesAppPreferences
import io.github.xinghe98.skein.state.SkeinThemeId
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.lang.reflect.Proxy
import java.security.InvalidKeyException
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

class AndroidPlatformCrashHardeningTest {

    @Before
    fun setUp() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    @After
    fun tearDown() {
        WorkspaceImageBitmapCache.clearForTest()
    }

    // -------------------------------------------------------------------------
    // 1. Android 16 (API 36+) terminal card FGS detach (ongoing = true, active = false)
    // -------------------------------------------------------------------------

    @Test
    fun `API 36 terminal card keeps ongoing true for promoted chip but detaches Foreground Service when active is false`() {
        var fgsEnsureCalls = 0
        var fallbackNotifyCalls = 0
        var fgsDetachCalls = 0
        var fgsRemoveCalls = 0

        val routingRenderer = object : AndroidLiveActivityRenderer {
            override fun render(model: AndroidLiveActivityCardModel) {
                dispatchLiveActivityModelToHost(
                    model = model,
                    ensureForeground = {
                        fgsEnsureCalls++
                        true
                    },
                    fallbackNotify = { fallbackNotifyCalls++ },
                    detachForeground = { fgsDetachCalls++ },
                )
            }

            override fun cancel() {
                fgsRemoveCalls++
            }
        }

        val bridge = AndroidLiveActivityBridge(
            renderer = routingRenderer,
            isApi36OrHigher = { true },
        )
        bridge.setAppInForeground(false)

        // Active run on API 36: active = true, ongoing = true -> promotes/keeps FGS
        val activeSnap = LiveActivitySnapshotDto(
            active = true,
            sessionId = "s-api36",
            projectName = "skein",
            title = "Run parity suite",
            status = ProtocolConstants.LIVE_STATUS_RUNNING,
            primaryPhase = ProtocolConstants.LIVE_PHASE_RUNNING,
            runningSessionCount = 1,
            activeCount = 1,
            rows = listOf(
                LiveActivityRowDto(
                    sessionId = "s-api36",
                    projectName = "skein",
                    title = "Run parity suite",
                    phase = ProtocolConstants.LIVE_PHASE_RUNNING,
                ),
            ),
        )
        bridge.sync(activeSnap, SkeinThemeId.DUSK_DARK.id, "en-US")
        assertEquals(1, fgsEnsureCalls)
        assertEquals(0, fgsDetachCalls)
        assertEquals(0, fallbackNotifyCalls)

        // Background run completes on API 36: ongoing stays true for Android 16 Promoted Ongoing
        // terminal chip, while active becomes false -> MUST detach FGS instead of re-entering FGS!
        val terminalSnap = LiveActivitySnapshotDto(
            active = false,
            status = ProtocolConstants.LIVE_STATUS_IDLE,
            primaryPhase = ProtocolConstants.LIVE_PHASE_COMPLETED,
        )
        bridge.end(terminalSnap, SkeinThemeId.DUSK_DARK.id, "en-US")

        val terminalModel = bridge.currentCardModel.value
        assertTrue("Expected retained terminal card on API 36 in background", terminalModel != null)
        assertTrue("API 36 terminal card must retain ongoing=true for promoted chip", terminalModel!!.ongoing)
        assertFalse("Terminal card must have active=false", terminalModel.active)
        assertEquals(AndroidLiveActivityPhase.COMPLETED, terminalModel.phase)
        assertEquals("FGS must NOT be re-promoted for terminal card", 1, fgsEnsureCalls)
        assertEquals("FGS must detach immediately when active becomes false", 1, fgsDetachCalls)
        assertEquals(0, fgsRemoveCalls)

        // Also verify direct failed terminal card on API 36 detaches FGS
        val failedTerminal = buildAndroidLiveActivityCardModel(
            inputRows = listOf(
                AndroidLiveActivityRow(
                    sessionId = "s-fail",
                    phase = AndroidLiveActivityPhase.FAILED,
                    title = "Failed build",
                    project = "skein",
                ),
            ),
            active = false,
            locale = "en-US",
            isApi36OrHigher = true,
        )
        assertTrue(failedTerminal.ongoing)
        assertFalse(failedTerminal.active)
        dispatchLiveActivityModelToHost(
            model = failedTerminal,
            ensureForeground = {
                fgsEnsureCalls++
                true
            },
            fallbackNotify = { fallbackNotifyCalls++ },
            detachForeground = { fgsDetachCalls++ },
        )
        assertEquals(1, fgsEnsureCalls)
        assertEquals(2, fgsDetachCalls)
    }

    // -------------------------------------------------------------------------
    // 2. WorkspaceImageBitmapCache byte-budget eviction & Android bitmap downsampling
    // -------------------------------------------------------------------------

    @Test
    fun `WorkspaceImageBitmapCache enforces 48 MiB byte budget eviction well before 64-entry cap`() {
        val sixteenMiB = 2048L * 2048L * 4L
        assertEquals(16L * 1024L * 1024L, sixteenMiB)

        // Three 2048x2048 ARGB_8888 images = 48 MiB == MAX_TOTAL_BYTES
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-1", width = 2048, height = 2048)
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-2", width = 2048, height = 2048)
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-3", width = 2048, height = 2048)

        assertEquals(3, WorkspaceImageBitmapCache.sizeForTest())
        assertEquals(WorkspaceImageBitmapCache.MAX_TOTAL_BYTES, WorkspaceImageBitmapCache.totalBytesForTest())
        assertTrue(WorkspaceImageBitmapCache.contains("img-1"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-2"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-3"))

        // Caching a failed/empty 0-byte decode does not evict existing valid bitmaps
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-corrupt", width = 0, height = 0)
        assertEquals(4, WorkspaceImageBitmapCache.sizeForTest())
        assertTrue(WorkspaceImageBitmapCache.contains("img-1"))

        // Inserting a 4th 16 MiB image evicts oldest entries until totalBytes <= 48 MiB
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-4", width = 2048, height = 2048)
        assertFalse("Oldest 16 MiB image img-1 must be evicted by byte budget", WorkspaceImageBitmapCache.contains("img-1"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-2"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-3"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-4"))
        assertTrue(WorkspaceImageBitmapCache.totalBytesForTest() <= WorkspaceImageBitmapCache.MAX_TOTAL_BYTES)
        assertEquals(48L * 1024L * 1024L, WorkspaceImageBitmapCache.totalBytesForTest())

        // Inserting a 20 MiB image (2560x2048) evicts enough oldest entries to stay <= 48 MiB
        WorkspaceImageBitmapCache.putSizedEntryForTest("img-5", width = 2560, height = 2048)
        assertFalse(WorkspaceImageBitmapCache.contains("img-2"))
        assertFalse(WorkspaceImageBitmapCache.contains("img-3"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-4"))
        assertTrue(WorkspaceImageBitmapCache.contains("img-5"))
        assertEquals(36L * 1024L * 1024L, WorkspaceImageBitmapCache.totalBytesForTest())
        assertTrue(WorkspaceImageBitmapCache.totalBytesForTest() <= WorkspaceImageBitmapCache.MAX_TOTAL_BYTES)
    }

    @Test
    fun `computeBitmapInSampleSize keeps decoded dimensions within 2048px and 32 MiB HWUI canvas safety limit`() {
        assertEquals(1, computeBitmapInSampleSize(outWidth = 0, outHeight = 0))
        assertEquals(1, computeBitmapInSampleSize(outWidth = -10, outHeight = 100))
        assertEquals(1, computeBitmapInSampleSize(outWidth = 64, outHeight = 64))
        assertEquals(1, computeBitmapInSampleSize(outWidth = 2048, outHeight = 2048))

        // 4096x3072 (48 MiB raw) -> sampleSize 2 -> 2048x1536 (12 MiB)
        assertEquals(2, computeBitmapInSampleSize(outWidth = 4096, outHeight = 3072))

        // 4097x2048 -> sampleSize 4 so ceil(4097 / 4) = 1025 <= 2048
        assertEquals(4, computeBitmapInSampleSize(outWidth = 4097, outHeight = 2048))

        // 16000x12000 (732 MiB panorama) -> sampleSize 8 -> 2000x1500 (~11.4 MiB)
        val hugeSample = computeBitmapInSampleSize(outWidth = 16_000, outHeight = 12_000)
        assertEquals(8, hugeSample)
        val sampledW = (16_000 + hugeSample - 1) / hugeSample
        val sampledH = (12_000 + hugeSample - 1) / hugeSample
        assertTrue(sampledW <= MAX_DECODE_DIMENSION_PX)
        assertTrue(sampledH <= MAX_DECODE_DIMENSION_PX)
        assertTrue(sampledW.toLong() * sampledH.toLong() * 4L <= MAX_DECODE_BYTES)
    }

    // -------------------------------------------------------------------------
    // 3. KeystoreTokenStore caching & self-healing + SharedPreferences corruption safety
    // -------------------------------------------------------------------------

    @Test
    fun `KeystoreTokenStore caches decrypted records in memory and self-heals on invalidated key`() {
        val backingPrefs = createMapBackedSharedPreferences()
        var encryptCalls = 0
        var decryptCalls = 0
        var resetKeyCalls = 0
        var failNextEncrypt = true

        val store = KeystoreTokenStore(
            prefs = backingPrefs,
            keyAlias = "test_alias",
            encryptOverride = { plain ->
                encryptCalls++
                if (failNextEncrypt) {
                    failNextEncrypt = false
                    throw InvalidKeyException("Simulated KeyPermanentlyInvalidatedException")
                }
                "enc:$plain"
            },
            decryptOverride = { cipher ->
                decryptCalls++
                cipher.removePrefix("enc:")
            },
            resetKeyOverride = {
                resetKeyCalls++
            },
        )

        // First save triggers simulated key invalidation, deletes alias once, and succeeds on retry
        store.saveHost(HostInfo(id = "h-1", name = "Workstation"), token = "tok-secret-1")
        assertEquals("tok-secret-1", store.getToken("h-1"))
        store.awaitPendingWritesForTest()
        assertEquals(1, resetKeyCalls)
        assertEquals(2, encryptCalls)
        assertEquals(0, decryptCalls)

        // Repeated reads hit in-memory cache with zero decrypt calls
        assertEquals("tok-secret-1", store.getToken("h-1"))
        assertEquals("tok-secret-1", store.getToken("h-1"))
        assertEquals(1, store.getAllHosts().size)
        // No-op sequence update (0L -> 0L) performs zero decrypt and zero encrypt IPC
        store.updateHostSeq("h-1", 0L)
        assertEquals(0, decryptCalls)
        assertEquals(2, encryptCalls)
        store.awaitPendingWritesForTest()
        // Cold store instance over the same persisted preferences decrypts once then serves from cache
        val coldStore = KeystoreTokenStore(
            prefs = backingPrefs,
            keyAlias = "test_alias",
            encryptOverride = { "enc:$it" },
            decryptOverride = { cipher ->
                decryptCalls++
                cipher.removePrefix("enc:")
            },
        )
        assertEquals("tok-secret-1", coldStore.getToken("h-1"))
        assertEquals("tok-secret-1", coldStore.getToken("h-1"))
        assertEquals(1, coldStore.getAllHosts().size)
        assertEquals("Cold instance must decrypt persisted payload only once", 1, decryptCalls)

        // Unrecoverable hardware TEE failure on both attempts never crashes the process
        val brokenHardwareStore = KeystoreTokenStore(
            prefs = createMapBackedSharedPreferences(),
            keyAlias = "broken_alias",
            encryptOverride = { throw IllegalStateException("Hardware keystore unavailable") },
            decryptOverride = { throw IllegalStateException("Hardware keystore unavailable") },
            resetKeyOverride = { resetKeyCalls++ },
        )
        brokenHardwareStore.saveToken("h-ram", "tok-ram-only")
        assertEquals("tok-ram-only", brokenHardwareStore.getToken("h-ram"))
    }

    @Test
    fun `updateHostSeq publishes the cursor in memory before the background encrypt finishes`() {
        val backingPrefs = createMapBackedSharedPreferences()
        val encryptEntered = CountDownLatch(1)
        val allowEncrypt = CountDownLatch(1)
        val blockFirstSeq42 = AtomicBoolean(true)
        val store = KeystoreTokenStore(
            prefs = backingPrefs,
            keyAlias = "seq_alias",
            encryptOverride = { plain ->
                if (plain.contains("\"last_seq\":42") && blockFirstSeq42.compareAndSet(true, false)) {
                    encryptEntered.countDown()
                    check(allowEncrypt.await(2, TimeUnit.SECONDS)) {
                        "timed out waiting to release blocked seq encrypt"
                    }
                }
                "enc:$plain"
            },
            decryptOverride = { it.removePrefix("enc:") },
        )
        store.saveHost(HostInfo(id = "h-1", name = "Workstation"), token = "tok-seq")
        store.awaitPendingWritesForTest()
        store.updateHostSeq("h-1", 42L)
        assertEquals(42L, store.getAllHosts().single().lastSeq)
        assertTrue(encryptEntered.await(2, TimeUnit.SECONDS))
        val persistedWhileBlocked = backingPrefs.getString("hosts_encrypted_v1", null)
        assertNotNull(persistedWhileBlocked)
        assertFalse(persistedWhileBlocked!!.contains("\"last_seq\":42"))
        store.saveToken("h-1", "tok-seq-2")
        allowEncrypt.countDown()
        store.awaitPendingWritesForTest()
        val coldStore = KeystoreTokenStore(
            prefs = backingPrefs,
            keyAlias = "seq_alias",
            encryptOverride = { "enc:$it" },
            decryptOverride = { it.removePrefix("enc:") },
        )
        assertEquals("tok-seq-2", coldStore.getToken("h-1"))
        assertEquals(42L, coldStore.getAllHosts().single().lastSeq)
    }

    @Test
    fun `saveHost saveToken and removeHost publish in memory immediately and encrypt off caller thread`() {
        val backingPrefs = createMapBackedSharedPreferences()
        val encryptEntered = CountDownLatch(1)
        val allowEncrypt = CountDownLatch(1)
        val callerThread = Thread.currentThread()
        val encryptThreads = mutableListOf<Thread>()
        val store = KeystoreTokenStore(
            prefs = backingPrefs,
            keyAlias = "async_write_alias",
            encryptOverride = { plain ->
                synchronized(encryptThreads) { encryptThreads.add(Thread.currentThread()) }
                if (encryptEntered.count > 0L) {
                    encryptEntered.countDown()
                    check(allowEncrypt.await(2, TimeUnit.SECONDS)) {
                        "timed out waiting to release blocked async encrypt"
                    }
                }
                "enc:$plain"
            },
            decryptOverride = { it.removePrefix("enc:") },
        )

        store.saveHost(HostInfo(id = "h-async", name = "AsyncHost"), token = "tok-1")
        assertEquals("tok-1", store.getToken("h-async"))
        assertTrue(encryptEntered.await(2, TimeUnit.SECONDS))

        // While the first hardware encrypt is blocked, saveToken and removeHost must return
        // immediately without stalling the caller thread.
        store.saveToken("h-async", "tok-2")
        assertEquals("tok-2", store.getToken("h-async"))
        store.removeHost("h-async")
        assertNull(store.getToken("h-async"))
        assertTrue(store.getAllHosts().isEmpty())

        allowEncrypt.countDown()
        store.awaitPendingWritesForTest()

        synchronized(encryptThreads) {
            assertTrue("Expected at least one background encrypt call", encryptThreads.isNotEmpty())
            assertTrue(
                "Hardware encrypt must run off the caller thread",
                encryptThreads.none { it === callerThread },
            )
        }
        val coldStore = KeystoreTokenStore(
            prefs = backingPrefs,
            keyAlias = "async_write_alias",
            encryptOverride = { "enc:$it" },
            decryptOverride = { it.removePrefix("enc:") },
        )
        assertTrue(coldStore.getAllHosts().isEmpty())
    }

    @Test
    fun `SharedPreferencesAppPreferences survives ClassCastException and Editor failures with safe defaults`() {
        val poisoned = createPoisonedSharedPreferences()
        val appPrefs = SharedPreferencesAppPreferences(poisoned)

        assertEquals(SkeinThemeId.fromId(null), appPrefs.getThemeId())
        assertEquals(AppLanguage.fromTag(null), appPrefs.getLanguage())
        assertFalse(appPrefs.isDemoMode())
        assertEquals(SessionGroupMode.fromWireValue(null), appPrefs.getSessionGroupMode())
        assertEquals(SessionSortOrder.fromWireValue(null), appPrefs.getSessionSortOrder())
        assertTrue(appPrefs.isInsetCards())
        assertEquals(DiffOrderMode.fromId(null), appPrefs.getDiffOrder())
        assertEquals(ProtocolConstants.HARNESS_CODEX, appPrefs.getDefaultHarness())
        assertEquals(ProtocolConstants.ACCESS_FULL_AUTO, appPrefs.getDefaultAccessMode())
        assertEquals(ApprovalPolicyMode.fromId(null), appPrefs.getApprovalPolicy())
        assertTrue(appPrefs.getStarredModels().isEmpty())
        assertEquals(NotificationSoundPrefs(), appPrefs.getSoundPrefs())
        assertTrue(appPrefs.isLiveUpdatesEnabled())

        // Mutations on broken SharedPreferences must never throw
        appPrefs.setThemeId(SkeinThemeId.DUSK_DARK)
        appPrefs.setLanguage(AppLanguage.EN_US)
        appPrefs.setDemoMode(true)
        appPrefs.setInsetCards(false)
        appPrefs.setStarredModels(setOf("gpt-5"))
        appPrefs.setSoundPrefs(NotificationSoundPrefs(enabled = false))
        appPrefs.setLiveUpdatesEnabled(false)
    }

    // -------------------------------------------------------------------------
    // 4. Clipboard Binder transaction clamping
    // -------------------------------------------------------------------------

    @Test
    fun `clampClipboardText preserves normal payloads and truncates multi-megabyte text safely below Binder limit`() {
        val normal = "skein clipboard snippet"
        assertEquals(normal, clampClipboardText(normal))

        val huge = "x".repeat(MAX_CLIPBOARD_CHARS + 500_000)
        val clamped = clampClipboardText(huge)
        assertEquals(MAX_CLIPBOARD_CHARS, clamped.length)
        assertNull(clampClipboardText("").takeIf { it.isNotEmpty() })
    }

    // -------------------------------------------------------------------------
    // Dynamic proxy helpers for SharedPreferences
    // -------------------------------------------------------------------------

    private fun createPoisonedSharedPreferences(): SharedPreferences =
        Proxy.newProxyInstance(
            SharedPreferences::class.java.classLoader,
            arrayOf(SharedPreferences::class.java),
        ) { _, method, _ ->
            when (method.name) {
                "toString" -> "PoisonedSharedPreferences"
                "hashCode" -> 0
                "equals" -> false
                "edit" -> throw IllegalStateException("Corrupted prefs editor")
                else -> throw ClassCastException("Corrupted XML value type for ${method.name}")
            }
        } as SharedPreferences

    private fun createMapBackedSharedPreferences(): SharedPreferences {
        val storage = ConcurrentHashMap<String, Any>()
        lateinit var prefsProxy: SharedPreferences

        val editorProxy = Proxy.newProxyInstance(
            SharedPreferences.Editor::class.java.classLoader,
            arrayOf(SharedPreferences.Editor::class.java),
        ) { proxy, method, args ->
            when (method.name) {
                "putString", "putBoolean", "putInt", "putLong", "putFloat", "putStringSet" -> {
                    val key = args?.getOrNull(0) as? String
                    val value = args?.getOrNull(1)
                    if (key != null) {
                        if (value == null) storage.remove(key) else storage[key] = value
                    }
                    proxy
                }
                "remove" -> {
                    val key = args?.getOrNull(0) as? String
                    if (key != null) storage.remove(key)
                    proxy
                }
                "clear" -> {
                    storage.clear()
                    proxy
                }
                "commit" -> true
                "apply" -> Unit
                "toString" -> "MapBackedEditor"
                "hashCode" -> 1
                "equals" -> proxy === args?.getOrNull(0)
                else -> proxy
            }
        } as SharedPreferences.Editor

        prefsProxy = Proxy.newProxyInstance(
            SharedPreferences::class.java.classLoader,
            arrayOf(SharedPreferences::class.java),
        ) { proxy, method, args ->
            val key = args?.getOrNull(0) as? String
            val defVal = args?.getOrNull(1)
            when (method.name) {
                "getString" -> (if (key != null) storage[key] as? String else null) ?: defVal
                "getBoolean" -> (if (key != null) storage[key] as? Boolean else null) ?: (defVal as? Boolean ?: false)
                "getInt" -> (if (key != null) storage[key] as? Int else null) ?: (defVal as? Int ?: 0)
                "getLong" -> (if (key != null) storage[key] as? Long else null) ?: (defVal as? Long ?: 0L)
                "getFloat" -> (if (key != null) storage[key] as? Float else null) ?: (defVal as? Float ?: 0f)
                "getStringSet" -> (if (key != null) storage[key] as? Set<*> else null) ?: defVal
                "getAll" -> HashMap(storage)
                "contains" -> key != null && storage.containsKey(key)
                "edit" -> editorProxy
                "registerOnSharedPreferenceChangeListener",
                "unregisterOnSharedPreferenceChangeListener",
                -> Unit
                "toString" -> "MapBackedSharedPreferences"
                "hashCode" -> 2
                "equals" -> proxy === args?.getOrNull(0)
                else -> defVal
            }
        } as SharedPreferences

        return prefsProxy
    }
}
