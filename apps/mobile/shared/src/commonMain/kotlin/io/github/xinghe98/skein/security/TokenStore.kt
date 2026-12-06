package io.github.xinghe98.skein.security

import io.github.xinghe98.skein.platform.PlatformLock
import io.github.xinghe98.skein.protocol.HostInfo
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class StoredHostRecord(
    val host: HostInfo,
    val token: String = "",
    @SerialName("last_seq") val lastSeq: Long = 0L,
)

/**
 * Abstraction for persisting paired host descriptors, 256-bit bearer access tokens,
 * and gapless after_seq replay cursors.
 */
interface TokenStore {
    fun saveHost(host: HostInfo, token: String = getToken(host.id).orEmpty())
    fun saveToken(hostId: String, token: String)
    fun updateHostSeq(hostId: String, lastSeq: Long)
    fun getToken(hostId: String): String?
    fun getAllHosts(): List<StoredHostRecord>
    fun removeHost(hostId: String)
}

/**
 * Pure multiplatform in-memory TokenStore for unit tests & preview sessions.
 */
class InMemoryTokenStore(
    initialRecords: List<StoredHostRecord> = emptyList(),
) : TokenStore {
    private val lock = PlatformLock()
    private val hosts = LinkedHashMap<String, HostInfo>()
    private val tokens = LinkedHashMap<String, String>()
    private val seqs = LinkedHashMap<String, Long>()

    init {
        initialRecords.forEach { rec ->
            hosts[rec.host.id] = rec.host
            if (rec.token.isNotBlank()) {
                tokens[rec.host.id] = rec.token
            }
            if (rec.lastSeq > 0L) {
                seqs[rec.host.id] = rec.lastSeq
            }
        }
    }

    override fun saveHost(host: HostInfo, token: String) {
        if (host.id.isBlank()) return
        lock.withLock {
            hosts[host.id] = host
            if (token.isNotBlank()) {
                tokens[host.id] = token
            }
        }
    }

    override fun saveToken(hostId: String, token: String) {
        if (hostId.isBlank() || token.isBlank()) return
        lock.withLock {
            tokens[hostId] = token
        }
    }

    override fun updateHostSeq(hostId: String, lastSeq: Long) {
        if (hostId.isBlank() || lastSeq < 0L) return
        lock.withLock {
            seqs[hostId] = lastSeq
        }
    }

    override fun getToken(hostId: String): String? = lock.withLock { tokens[hostId] }

    override fun getAllHosts(): List<StoredHostRecord> = lock.withLock {
        hosts.values
            .sortedBy { it.name.lowercase() }
            .map { host ->
                StoredHostRecord(
                    host = host,
                    token = tokens[host.id].orEmpty(),
                    lastSeq = seqs[host.id] ?: 0L,
                )
            }
    }

    override fun removeHost(hostId: String) {
        lock.withLock {
            hosts.remove(hostId)
            tokens.remove(hostId)
            seqs.remove(hostId)
        }
    }
}
