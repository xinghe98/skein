package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.platform.ProjectIconBitmapCache
import io.github.xinghe98.skein.platform.WorkspaceImageBitmapCache
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/**
 * Shared single-flight snapshot coordinator used by both Android [GomobileBridgeClient]
 * and iOS [IosBridgeClient].
 *
 * Ensures that at most ONE native `SnapshotJSON()` / `HydrateHostWorkspaceJSON()` string
 * allocation and `kotlinx.serialization` decode can ever be in flight at any instant,
 * eliminating concurrent dual-snapshot heap doubling on memory-constrained mobile devices.
 * On out-of-memory errors, proactively evicts decoded image caches before propagating so
 * transient memory spikes never leave caches pinned.
 */
internal fun isOutOfMemoryError(err: Throwable?): Boolean {
    var cur = err
    var depth = 0
    while (cur != null && depth < 8) {
        if (cur::class.simpleName == "OutOfMemoryError") return true
        cur = cur.cause
        depth++
    }
    return false
}

internal class SingleFlightSnapshotExecutor(
    private val onMemoryPressure: () -> Unit = {
        WorkspaceImageBitmapCache.clear()
        ProjectIconBitmapCache.clear()
    },
) {
    private val mutex = Mutex()

    suspend fun <T> runExclusive(block: suspend () -> T): T =
        mutex.withLock {
            try {
                block()
            } catch (err: Error) {
                if (isOutOfMemoryError(err)) {
                    runCatching { onMemoryPressure() }
                }
                throw err
            }
        }
}
