package io.github.xinghe98.skein.platform

/**
 * Returns the device's current local timezone offset from UTC in minutes
 * (e.g. +480 for UTC+8, -420 for UTC-7) for local-day bucketing in `usage.summary`.
 */
expect fun currentTimezoneOffsetMinutes(): Int
