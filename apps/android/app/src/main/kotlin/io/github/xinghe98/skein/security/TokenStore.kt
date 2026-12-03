package io.github.xinghe98.skein.security

import android.content.Context
import android.content.SharedPreferences
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.ProtocolJson
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import java.nio.charset.StandardCharsets
import java.security.KeyStore
import java.util.concurrent.ConcurrentHashMap
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec

@Serializable
data class StoredHostRecord(
    val host: HostInfo,
    val token: String = "",
)

/**
 * Abstraction for persisting paired host descriptors and 256-bit bearer access tokens.
 */
interface TokenStore {
    fun saveHost(host: HostInfo, token: String = getToken(host.id).orEmpty())
    fun saveToken(hostId: String, token: String)
    fun getToken(hostId: String): String?
    fun getAllHosts(): List<StoredHostRecord>
    fun removeHost(hostId: String)
}

/**
 * JVM-test-friendly in-memory TokenStore.
 */
class InMemoryTokenStore(
    initialRecords: List<StoredHostRecord> = emptyList(),
) : TokenStore {
    private val hosts = ConcurrentHashMap<String, HostInfo>()
    private val tokens = ConcurrentHashMap<String, String>()

    init {
        initialRecords.forEach { rec ->
            hosts[rec.host.id] = rec.host
            if (rec.token.isNotBlank()) {
                tokens[rec.host.id] = rec.token
            }
        }
    }

    override fun saveHost(host: HostInfo, token: String) {
        if (host.id.isBlank()) return
        hosts[host.id] = host
        if (token.isNotBlank()) {
            tokens[host.id] = token
        }
    }

    override fun saveToken(hostId: String, token: String) {
        if (hostId.isBlank() || token.isBlank()) return
        tokens[hostId] = token
    }

    override fun getToken(hostId: String): String? = tokens[hostId]

    override fun getAllHosts(): List<StoredHostRecord> =
        hosts.values
            .sortedBy { it.name.lowercase() }
            .map { host -> StoredHostRecord(host = host, token = tokens[host.id].orEmpty()) }

    override fun removeHost(hostId: String) {
        hosts.remove(hostId)
        tokens.remove(hostId)
    }
}

/**
 * Hardware-backed AES/GCM/NoPadding credential store using AndroidKeyStore + private SharedPreferences.
 * Persists both HostInfo descriptors and 256-bit bearer tokens encrypted at rest.
 */
class KeystoreTokenStore(
    context: Context,
    prefsName: String = DEFAULT_PREFS_NAME,
    private val keyAlias: String = DEFAULT_KEY_ALIAS,
) : TokenStore {
    private val prefs: SharedPreferences =
        context.applicationContext.getSharedPreferences(prefsName, Context.MODE_PRIVATE)
    private val lock = Any()

    override fun saveHost(host: HostInfo, token: String) {
        if (host.id.isBlank()) return
        synchronized(lock) {
            val records = loadRecordsLocked().associateBy { it.host.id }.toMutableMap()
            val resolvedToken = token.ifBlank { records[host.id]?.token.orEmpty() }
            records[host.id] = StoredHostRecord(host = host, token = resolvedToken)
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
            val remaining = loadRecordsLocked().filterNot { it.host.id == hostId }
            persistRecordsLocked(remaining)
        }
    }

    private fun loadRecordsLocked(): List<StoredHostRecord> {
        val blob = prefs.getString(KEY_ENCRYPTED_HOSTS, null) ?: return emptyList()
        return runCatching {
            val rawJson = decrypt(blob)
            ProtocolJson.decodeFromString<List<StoredHostRecord>>(rawJson)
        }.getOrDefault(emptyList())
    }

    private fun persistRecordsLocked(records: List<StoredHostRecord>) {
        val serialized = ProtocolJson.encodeToString(records)
        val encrypted = encrypt(serialized)
        prefs.edit().putString(KEY_ENCRYPTED_HOSTS, encrypted).apply()
    }

    private fun getOrCreateKey(): SecretKey {
        val ks = KeyStore.getInstance(ANDROID_KEYSTORE).apply { load(null) }
        val existing = ks.getKey(keyAlias, null) as? SecretKey
        if (existing != null) {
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
        return keyGenerator.generateKey()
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

    companion object {
        private const val ANDROID_KEYSTORE = "AndroidKeyStore"
        private const val TRANSFORMATION = "AES/GCM/NoPadding"
        private const val GCM_TAG_BITS = 128
        private const val DEFAULT_PREFS_NAME = "skein_keystore_tokens"
        private const val DEFAULT_KEY_ALIAS = "skein_token_aes_gcm"
        private const val KEY_ENCRYPTED_HOSTS = "hosts_encrypted_v1"
    }
}
