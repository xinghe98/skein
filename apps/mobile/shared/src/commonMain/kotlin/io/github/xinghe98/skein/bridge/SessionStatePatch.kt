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
        decodedSession.id.isNotBlank() -> if (decodedSession.hostId.isBlank() && existing != null && existing.hostId.isNotBlank()) {
            decodedSession.copy(hostId = existing.hostId)
        } else {
            decodedSession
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
