package io.github.xinghe98.skein

import io.github.xinghe98.skein.i18n.SkeinErrorLocalizer
import io.github.xinghe98.skein.i18n.SkeinStr
import io.github.xinghe98.skein.i18n.UiMessageSpec
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.protocol.RPCError
import kotlinx.serialization.json.JsonPrimitive
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertIs

class HarnessUnavailableErrorParityTest {

    @Test
    fun rpcErrorWithHarnessAndReasonMatchesDesktopBilingualFormat() {
        val rpcErr = RPCError(
            code = -32006,
            errorCode = ProtocolConstants.ERR_HARNESS_UNAVAILABLE,
            message = "ACP initialize failed: context deadline exceeded",
            args = mapOf(
                "harness" to JsonPrimitive("droid"),
                "reason" to JsonPrimitive("ACP initialize failed: context deadline exceeded"),
            ),
        )

        val spec = SkeinErrorLocalizer.fromRpcError(rpcErr)
        val keySpec = assertIs<UiMessageSpec.StringKeySpec>(spec)
        assertEquals(SkeinStr.err_harness_unavailable_detail, keySpec.key)

        assertEquals(
            "Harness droid is unavailable on this host: ACP initialize failed: context deadline exceeded",
            spec.resolve("en-US"),
        )
        assertEquals(
            "当前主机不可用 Harness：droid（ACP initialize failed: context deadline exceeded）。",
            spec.resolve("zh-CN"),
        )
    }

    @Test
    fun rpcErrorWithoutReasonPreservesGenericMessage() {
        val rpcErr = RPCError(
            code = -32006,
            errorCode = ProtocolConstants.ERR_HARNESS_UNAVAILABLE,
            message = "opencode unavailable",
            args = mapOf("harness" to JsonPrimitive("opencode")),
        )

        val spec = SkeinErrorLocalizer.fromRpcError(rpcErr)
        val keySpec = assertIs<UiMessageSpec.StringKeySpec>(spec)
        assertEquals(SkeinStr.err_harness_unavailable, keySpec.key)
        assertEquals("Harness opencode is unavailable on this host.", spec.resolve("en-US"))
        assertEquals("当前主机不可用 Harness：opencode。", spec.resolve("zh-CN"))
    }

    @Test
    fun throwableBracketErrorExtractsReasonWhileBareCodePreservesGenericKey() {
        val detailed = SkeinErrorLocalizer.fromThrowable(
            IllegalStateException("[ERR_HARNESS_UNAVAILABLE:-32006] ACP initialize failed: context deadline exceeded"),
        )
        val detailedKey = assertIs<UiMessageSpec.StringKeySpec>(detailed)
        assertEquals(SkeinStr.err_harness_unavailable_detail, detailedKey.key)
        assertEquals(
            "Harness ? is unavailable on this host: ACP initialize failed: context deadline exceeded",
            detailed.resolve("en-US"),
        )
        assertEquals(
            "当前主机不可用 Harness：?（ACP initialize failed: context deadline exceeded）。",
            detailed.resolve("zh-CN"),
        )

        val bare = SkeinErrorLocalizer.fromThrowable(IllegalStateException("ERR_HARNESS_UNAVAILABLE"))
        val bareKey = assertIs<UiMessageSpec.StringKeySpec>(bare)
        assertEquals(SkeinStr.err_harness_unavailable, bareKey.key)
    }
}
