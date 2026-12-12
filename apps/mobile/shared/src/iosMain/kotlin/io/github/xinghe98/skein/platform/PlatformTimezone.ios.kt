package io.github.xinghe98.skein.platform

import platform.Foundation.NSTimeZone
import platform.Foundation.localTimeZone
import platform.Foundation.secondsFromGMT

actual fun currentTimezoneOffsetMinutes(): Int =
    (NSTimeZone.localTimeZone.secondsFromGMT / 60L).toInt()
