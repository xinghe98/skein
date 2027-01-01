package io.github.xinghe98.skein.security

import android.content.Context
import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.ProtocolJson
import kotlinx.serialization.encodeToString
import java.nio.charset.StandardCharsets
import java.security.KeyStore
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/**
 * Hardware-backed AES/GCM/NoPadding credential store using AndroidKeyStore + private SharedPreferences.
 * Persists both HostInfo descriptors and 256-bit bearer tokens encrypted at rest.
 */
class KeystoreTokenStore internal constructor(
    private val prefs: SharedPreferences,
    private val keyAlias: String,
    private val encryptOverride: ((String) -> String)? = null,
    private val decryptOverride: ((String) -> String)? = null,
    private val resetKeyOverride: (() -> Unit)? = null,
) : TokenStore {
    constructor(
        context: Context,
        prefsName: String = DEFAULT_PREFS_NAME,
        keyAlias: String = DEFAULT_KEY_ALIAS,
    ) : this(
        prefs = context.applicationContext.getSharedPreferences(prefsName, Context.MODE_PRIVATE),
        keyAlias = keyAlias,
    )

    private val lock = Any()
    private var cachedRecords: List<StoredHostRecord>? = null
    @Volatile
    private var cachedKey: SecretKey? = null
    private var persistGeneration: Long = 0L
    private val seqWriteExecutor: ExecutorService by lazy {
        Executors.newSingleThreadExecutor { runnable ->
            Thread(runnable, "skein-keystore-seq").apply { isDaemon = true }
        }
    }

    override fun saveHost(host: HostInfo, token: String) {
        if (host.id.isBlank()) return
        synchronized(lock) {
            val records = loadRecordsLocked().associateBy { it.host.id }.toMutableMap()
            val existing = records[host.id]
            val resolvedToken = token.ifBlank { existing?.token.orEmpty() }
            val resolvedSeq = existing?.lastSeq ?: 0L
            records[host.id] = StoredHostRecord(
                host = host,
                token = resolvedToken,
                lastSeq = resolvedSeq,
            )
            persistRecordsLocked(records.values.sortedBy { it.host.name.lowercase() })
        }
    }

    override fun saveToken(hostId: String, token: String) {
        if (hostId.isBlank() || token.isBlank()) return
        synchronized(lock) {
            val records = loadRecordsLocked().associateBy { it.host.id }.toMutableMap()
            val existing = records[hostId]
            if (existing != null) {
                records[hostId] = existing.copy(token = token)
            } else {
                records[hostId] = StoredHostRecord(
                    host = HostInfo(id = hostId, name = hostId),
                    token = token,
                )
            }
            persistRecordsLocked(records.values.sortedBy { it.host.name.lowercase() })
        }
    }

    override fun updateHostSeq(hostId: String, lastSeq: Long) {
        if (hostId.isBlank() || lastSeq < 0L) return
        val pending = synchronized(lock) {
            val records = loadRecordsLocked().associateBy { it.host.id }.toMutableMap()
            val existing = records[hostId] ?: return@synchronized null
            if (existing.lastSeq == lastSeq) return@synchronized null
            records[hostId] = existing.copy(lastSeq = lastSeq)
            val snapshot = records.values.sortedBy { it.host.name.lowercase() }
            cachedRecords = snapshot
            val serialized = try {
                ProtocolJson.encodeToString(snapshot)
            } catch (_: Throwable) {
                persistGeneration += 1L
                return@synchronized null
            }
            serialized to ++persistGeneration
        } ?: return
        val (serialized, generation) = pending
        seqWriteExecutor.execute {
            persistSerializedPayload(serialized, generation)
        }
    }

    override fun getToken(hostId: String): String? {
        if (hostId.isBlank()) return null
        synchronized(lock) {
            return loadRecordsLocked()
                .firstOrNull { it.host.id == hostId }
                ?.token
                ?.ifBlank { null }
        }
    }

    override fun getAllHosts(): List<StoredHostRecord> =
        synchronized(lock) {
            loadRecordsLocked()
        }

    override fun removeHost(hostId: String) {
        if (hostId.isBlank()) return
        synchronized(lock) {
            val current = loadRecordsLocked()
            val remaining = current.filterNot { it.host.id == hostId }
            if (remaining.size == current.size) return
            persistRecordsLocked(remaining)
        }
    }

    private fun loadRecordsLocked(): List<StoredHostRecord> {
        cachedRecords?.let { return it }
        val blob = runCatching { prefs.getString(KEY_ENCRYPTED_HOSTS, null) }.getOrNull()
        if (blob.isNullOrBlank()) {
            cachedRecords = emptyList()
            return emptyList()
        }
        val loaded = runCatching {
            val rawJson = decryptPayload(blob)
            ProtocolJson.decodeFromString<List<StoredHostRecord>>(rawJson)
        }.getOrDefault(emptyList())
        cachedRecords = loaded
        return loaded
    }

    private fun persistRecordsLocked(records: List<StoredHostRecord>) {
        val snapshot = records.toList()
        cachedRecords = snapshot
        val generation = ++persistGeneration
        try {
            val serialized = ProtocolJson.encodeToString(snapshot)
            val encrypted = encryptPayloadWithKeyReset(serialized) ?: return
            if (generation != persistGeneration) return
            prefs.edit().putString(KEY_ENCRYPTED_HOSTS, encrypted).apply()
        } catch (_: Throwable) {
            // Swallow unrecoverable hardware Keystore / SharedPreferences errors after key-reset
            // retry so credential writes never crash the app; cachedRecords remains valid in RAM.
        }
    }

    private fun encryptPayload(plainText: String): String =
        encryptOverride?.invoke(plainText) ?: encrypt(plainText)

    private fun decryptPayload(payload: String): String =
        decryptOverride?.invoke(payload) ?: decrypt(payload)

    private fun resetKeyEntryBestEffort() {
        val overrideFn = resetKeyOverride
        if (overrideFn != null) {
            runCatching { overrideFn.invoke() }
        } else {
            runCatching {
                KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }.deleteEntry(keyAlias)
            }
        }
        synchronized(lock) {
            cachedKey = null
        }
    }

    private fun getOrCreateKey(): SecretKey {
        synchronized(lock) {
            cachedKey?.let { return it }
            val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
            val existing = ks.getKey(keyAlias, null) as? SecretKey
            if (existing != null) {
                cachedKey = existing
                return existing
            }
            val keyGenerator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, ANDROID_KEYSTORE)
            val spec = KeyGenParameterSpec.Builder(
                keyAlias,
                KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
            )
                .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                .setKeySize(256)
                .build()
            keyGenerator.init(spec)
            return keyGenerator.generateKey().also { cachedKey = it }
        }
    }

    private fun encrypt(plainText: String): String {
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.ENCRYPT_MODE, getOrCreateKey())
        val iv = cipher.iv
        val cipherBytes = cipher.doFinal(plainText.toByteArray(StandardCharsets.UTF_8))
        val ivB64 = Base64.encodeToString(iv, Base64.NO_WRAP)
        val dataB64 = Base64.encodeToString(cipherBytes, Base64.NO_WRAP)
        return "$ivB64:$dataB64"
    }

    private fun decrypt(payload: String): String {
        val parts = payload.split(":", limit = 2)
        require(parts.size == 2) { "Malformed encrypted store payload" }
        val iv = Base64.decode(parts[0], Base64.NO_WRAP)
        val cipherBytes = Base64.decode(parts[1], Base64.NO_WRAP)
        val cipher = Cipher.getInstance(TRANSFORMATION)
        cipher.init(Cipher.DECRYPT_MODE, getOrCreateKey(), GCMParameterSpec(GCM_TAG_BITS, iv))
        val plainBytes = cipher.doFinal(cipherBytes)
        return String(plainBytes, StandardCharsets.UTF_8)
    }
    private fun persistSerializedPayload(serialized: String, generation: Long) {
        val encrypted = encryptPayloadWithKeyReset(serialized) ?: return
        synchronized(lock) {
            if (generation != persistGeneration) return
            try {
                prefs.edit().putString(KEY_ENCRYPTED_HOSTS, encrypted).apply()
            } catch (_: Throwable) {
                // Cached records stay authoritative if the disk write fails.
            }
        }
    }

    private fun encryptPayloadWithKeyReset(serialized: String): String? =
        try {
            encryptPayload(serialized)
        } catch (_: Throwable) {
            resetKeyEntryBestEffort()
            try {
                encryptPayload(serialized)
            } catch (_: Throwable) {
                null
            }
        }

    internal fun awaitPendingWritesForTest(timeoutMs: Long = 2000L) {
        seqWriteExecutor.submit {}.get(timeoutMs, TimeUnit.MILLISECONDS)
    }


    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val GCM_TAG_BITS = 128
        private const val DEFAULT_PREFS_NAME = "skein_keystore_tokens"
        private const val DEFAULT_KEY_ALIAS = "skein_token_aes_gcm"
        private const val KEY_ENCRYPTED_HOSTS = "hosts_encrypted_v1"
    }
}
