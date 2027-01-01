package io.github.xinghe98.skein.security

import io.github.xinghe98.skein.IosTokenStoreDriver
import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.protocol.HostInfo
import io.github.xinghe98.skein.protocol.ProtocolJson
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.serialization.encodeToString

/**
 * iOS Keychain-backed TokenStore adapter delegating secret storage to Swift [IosTokenStoreDriver].
 *
 * Reads hit an in-memory cache after the first Keychain load. Mutations update that cache
 * synchronously under [lock] and enqueue the Keychain IPC on a single background consumer so
 * callers (including the main thread) never block on `SecItem` writes, while a later read still
 * observes the latest records.
 */
class IosTokenStore(
    private val driver: IosTokenStoreDriver?,
) : TokenStore {
    private val lock = PlatformLock()
    private val fallback = InMemoryTokenStore()
    private var cachedRecords: List<StoredHostRecord>? = null
    private val writeChannel = Channel<KeychainWriteOp>(Channel.UNLIMITED)
    private val ioScope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    private sealed interface KeychainWriteOp {
        data class Put(val json: String) : KeychainWriteOp
        data object Remove : KeychainWriteOp
    }

    init {
        val keychain = driver
        if (keychain != null) {
            ioScope.launch {
                for (op in writeChannel) {
                    when (op) {
                        is KeychainWriteOp.Put -> keychain.put(KEY_STORED_HOSTS, op.json)
                        KeychainWriteOp.Remove -> keychain.remove(KEY_STORED_HOSTS)
                    }
                }
            }
        }
    }

    override fun saveHost(host: HostInfo, token: String) {
        if (host.id.isBlank()) return
        if (driver == null) {
            fallback.saveHost(host, token)
            return
        }
        lock.withLock {
            val records = loadRecordsLocked().associateBy { it.host.id }.toMutableMap()
            val existing = records[host.id]
            val resolvedToken = token.ifBlank { existing?.token.orEmpty() }
            val resolvedSeq = existing?.lastSeq ?: 0L
            records[host.id] = StoredHostRecord(host = host, token = resolvedToken, lastSeq = resolvedSeq)
            persistRecordsLocked(records.values.sortedBy { it.host.name.lowercase() })
        }
    }

    override fun saveToken(hostId: String, token: String) {
        if (hostId.isBlank() || token.isBlank()) return
        if (driver == null) {
            fallback.saveToken(hostId, token)
            return
        }
        lock.withLock {
            val records = loadRecordsLocked().associateBy { it.host.id }.toMutableMap()
            val existing = records[hostId]
            records[hostId] = if (existing != null) {
                existing.copy(token = token)
            } else {
                StoredHostRecord(host = HostInfo(id = hostId, name = hostId), token = token)
            }
            persistRecordsLocked(records.values.sortedBy { it.host.name.lowercase() })
        }
    }

    override fun updateHostSeq(hostId: String, lastSeq: Long) {
        if (hostId.isBlank() || lastSeq < 0L) return
        if (driver == null) {
            fallback.updateHostSeq(hostId, lastSeq)
            return
        }
        lock.withLock {
            val records = loadRecordsLocked().associateBy { it.host.id }.toMutableMap()
            val existing = records[hostId] ?: return@withLock
            if (existing.lastSeq == lastSeq) return@withLock
            records[hostId] = existing.copy(lastSeq = lastSeq)
            persistRecordsLocked(records.values.sortedBy { it.host.name.lowercase() })
        }
    }

    override fun getToken(hostId: String): String? {
        if (hostId.isBlank()) return null
        if (driver == null) return fallback.getToken(hostId)
        return lock.withLock {
            loadRecordsLocked().firstOrNull { it.host.id == hostId }?.token?.ifBlank { null }
        }
    }

    override fun getAllHosts(): List<StoredHostRecord> {
        if (driver == null) return fallback.getAllHosts()
        return lock.withLock { loadRecordsLocked() }
    }

    override fun removeHost(hostId: String) {
        if (hostId.isBlank()) return
        if (driver == null) {
            fallback.removeHost(hostId)
            return
        }
        lock.withLock {
            val remaining = loadRecordsLocked().filterNot { it.host.id == hostId }
            if (remaining.isEmpty()) {
                cachedRecords = emptyList()
                writeChannel.trySend(KeychainWriteOp.Remove)
            } else {
                persistRecordsLocked(remaining)
            }
        }
    }

    private fun loadRecordsLocked(): List<StoredHostRecord> {
        cachedRecords?.let { return it }
        val raw = driver?.get(KEY_STORED_HOSTS)
        if (raw.isNullOrBlank()) {
            cachedRecords = emptyList()
            return emptyList()
        }
        val loaded = runCatching { ProtocolJson.decodeFromString<List<StoredHostRecord>>(raw) }
            .getOrDefault(emptyList())
        cachedRecords = loaded
        return loaded
    }

    private fun persistRecordsLocked(records: List<StoredHostRecord>) {
        val snapshot = records.toList()
        cachedRecords = snapshot
        val json = ProtocolJson.encodeToString(snapshot)
        writeChannel.trySend(KeychainWriteOp.Put(json))
    }

    companion object {
        private const val KEY_STORED_HOSTS = "skein.keychain.hosts.v1"
    }
}
