package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.protocol.Session

internal fun applyPatchedSessionStateToSessions(
    currentSessions: Map<String, Session>,
    resolvedId: String,
    decodedSession: Session,
    unread: Boolean?,
    muted: Boolean?,
    pinned: Boolean?,
): Map<String, Session> {
    if (resolvedId.isBlank()) return currentSessions
    val existing = currentSessions[resolvedId]
    val patched = when {
        decodedSession.id.isNotBlank() -> {
            var merged = if (decodedSession.hostId.isBlank() && existing != null && existing.hostId.isNotBlank()) {
                decodedSession.copy(hostId = existing.hostId)
            } else {
                decodedSession
            }
            if (existing != null) {
                val isStaleSeq = existing.lastSeq > 0L &&
                    merged.lastSeq > 0L &&
                    merged.lastSeq < existing.lastSeq
                val preserveDiffCounts = merged.additions == 0 &&
                    merged.deletions == 0 &&
                    (existing.additions > 0 || existing.deletions > 0) &&
                    (isStaleSeq || merged.lastSeq == 0L || merged.lastSeq == existing.lastSeq)
                if (isStaleSeq) {
                    // Never regress newer live session sequence, status, approvals, or timestamps
                    // when a stale RPC response arrives out-of-order.
                    merged = merged.copy(
                        lastSeq = existing.lastSeq,
                        status = existing.status,
                        unreadApprovals = maxOf(existing.unreadApprovals, merged.unreadApprovals),
                        updatedAt = existing.updatedAt.ifBlank { merged.updatedAt },
                        additions = if (preserveDiffCounts) existing.additions else merged.additions,
                        deletions = if (preserveDiffCounts) existing.deletions else merged.deletions,
                        unread = unread ?: merged.unread,
                        muted = muted ?: merged.muted,
                        pinned = if (merged.archived) false else (pinned ?: merged.pinned),
                    )
                } else if (preserveDiffCounts) {
                    merged = merged.copy(
                        additions = existing.additions,
                        deletions = existing.deletions,
                    )
                }
            }
            merged
        }
        existing != null -> existing.copy(
            unread = unread ?: existing.unread,
            muted = muted ?: existing.muted,
            pinned = if (existing.archived) false else (pinned ?: existing.pinned),
        )
        else -> return currentSessions
    }
    if (patched.archived) {
        return if (currentSessions.containsKey(resolvedId)) {
            currentSessions - resolvedId
        } else {
            currentSessions
        }
    }
    if (existing == patched) return currentSessions
    return currentSessions + (resolvedId to patched)
}
