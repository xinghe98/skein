package io.github.xinghe98.skein.bridge

import io.github.xinghe98.skein.protocol.ProtocolConstants
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update

data class PlatformPushTokens(
    val platform: String = "",
    val alertToken: String = "",
    val liveActivityToken: String = "",
    val liveActivityStartToken: String = "",
    val environment: String = ProtocolConstants.PUSH_ENV_PRODUCTION,
    val topic: String = "",
    val liveActivityTokenCleared: Boolean = false,
) {
    val hasAnyToken: Boolean
        get() = alertToken.isNotBlank() || liveActivityToken.isNotBlank() || liveActivityStartToken.isNotBlank()
}

interface PushTokenSource {
    val tokens: StateFlow<PlatformPushTokens>
    fun requestRefresh() = Unit
}

class MutablePushTokenSource(
    initial: PlatformPushTokens = PlatformPushTokens(),
    private val onRefreshRequested: () -> Unit = {},
) : PushTokenSource {
    private val _tokens = MutableStateFlow(initial)
    override val tokens: StateFlow<PlatformPushTokens> = _tokens.asStateFlow()

    override fun requestRefresh() {
        runCatching { onRefreshRequested() }
    }

    fun update(transform: (PlatformPushTokens) -> PlatformPushTokens) {
        _tokens.update(transform)
    }

    fun updateAlertToken(
        platform: String,
        token: String,
        environment: String = ProtocolConstants.PUSH_ENV_PRODUCTION,
        topic: String = "",
    ) {
        val normalizedPlatform = platform.trim().lowercase()
        val normalizedToken = token.trim()
        val normalizedEnv = environment.trim().lowercase().ifEmpty { ProtocolConstants.PUSH_ENV_PRODUCTION }
        val normalizedTopic = topic.trim()
        _tokens.update { cur ->
            cur.copy(
                platform = normalizedPlatform.ifEmpty { cur.platform },
                alertToken = normalizedToken,
                environment = normalizedEnv,
                topic = normalizedTopic.ifEmpty { cur.topic },
            )
        }
    }

    fun updateLiveActivityToken(
        token: String,
        platform: String = ProtocolConstants.PUSH_PLATFORM_APNS,
        environment: String = "",
        topic: String = "",
    ) {
        val normalizedPlatform = platform.trim().lowercase()
        val normalizedToken = token.trim()
        val normalizedEnv = environment.trim().lowercase()
        val normalizedTopic = topic.trim()
        _tokens.update { cur ->
            cur.copy(
                platform = normalizedPlatform.ifEmpty { cur.platform },
                liveActivityToken = normalizedToken,
                environment = normalizedEnv.ifEmpty { cur.environment },
                topic = normalizedTopic.ifEmpty { cur.topic },
                liveActivityTokenCleared = normalizedToken.isEmpty(),
            )
        }
    }

    fun clearLiveActivityToken(
        platform: String = ProtocolConstants.PUSH_PLATFORM_APNS,
        environment: String = "",
        topic: String = "",
    ) {
        updateLiveActivityToken(
            token = "",
            platform = platform,
            environment = environment,
            topic = topic,
        )
    }

    fun updateLiveActivityStartToken(
        token: String,
        platform: String = ProtocolConstants.PUSH_PLATFORM_APNS,
        environment: String = "",
        topic: String = "",
    ) {
        val normalizedPlatform = platform.trim().lowercase()
        val normalizedToken = token.trim()
        val normalizedEnv = environment.trim().lowercase()
        val normalizedTopic = topic.trim()
        _tokens.update { cur ->
            cur.copy(
                platform = normalizedPlatform.ifEmpty { cur.platform },
                liveActivityStartToken = normalizedToken,
                environment = normalizedEnv.ifEmpty { cur.environment },
                topic = normalizedTopic.ifEmpty { cur.topic },
            )
        }
    }
}

object NoOpPushTokenSource : PushTokenSource {
    private val empty = MutableStateFlow(PlatformPushTokens())
    override val tokens: StateFlow<PlatformPushTokens> = empty.asStateFlow()
}
