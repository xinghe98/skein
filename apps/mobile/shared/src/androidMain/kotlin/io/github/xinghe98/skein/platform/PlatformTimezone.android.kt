package io.github.xinghe98.skein.platform

import java.util.TimeZone

actual fun currentTimezoneOffsetMinutes(): Int =
    TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60_000
