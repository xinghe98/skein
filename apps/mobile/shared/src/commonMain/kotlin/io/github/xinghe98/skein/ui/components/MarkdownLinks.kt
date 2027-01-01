package io.github.xinghe98.skein.ui.components

import io.github.xinghe98.skein.protocol.DiffFileStat
import io.github.xinghe98.skein.protocol.SessionTimeline
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive

data class MarkdownLinkContext(
    val worktreeRootPath: String = "",
    val projectRootPath: String = "",
    val diffFiles: List<DiffFileStat> = emptyList(),
    val worktreeFiles: List<String> = emptyList(),
) {
    internal var isLookupIndexInitialized: Boolean = false
        private set

    internal val lookupIndex: MarkdownFileLookupIndex by lazy(LazyThreadSafetyMode.PUBLICATION) {
        MarkdownFileLookupIndex.build(this).also {
            isLookupIndexInitialized = true
        }
    }

    companion object {
        val Empty = MarkdownLinkContext()
    }
}

internal data class IndexedDiffFileEntry(
    val stat: DiffFileStat,
    val normPath: String,
    val baseName: String,
)

internal data class IndexedWorktreeFileEntry(
    val rawPath: String,
    val normPath: String,
    val baseName: String,
)

internal class MarkdownFileLookupIndex(
    val contextKeyHash: Long,
    val normalizedRoots: List<String>,
    val exactDiffByNorm: Map<String, DiffFileStat>,
    val lowerDiffByNorm: Map<String, DiffFileStat>,
    val diffByExactBase: Map<String, DiffFileStat>,
    val diffByLowerBase: Map<String, DiffFileStat>,
    val diffEntriesByLowerBase: Map<String, List<IndexedDiffFileEntry>>,
    val normalizedDiffList: List<IndexedDiffFileEntry>,
    val exactWtByNorm: Map<String, String>,
    val lowerWtByNorm: Map<String, String>,
    val wtByExactBase: Map<String, String>,
    val wtByLowerBase: Map<String, String>,
    val wtEntriesByLowerBase: Map<String, List<IndexedWorktreeFileEntry>>,
    val normalizedWtList: List<IndexedWorktreeFileEntry>,
) {
    companion object {
        fun build(context: MarkdownLinkContext): MarkdownFileLookupIndex {
            var h = -3750763034362895579L
            fun mixInt(v: Int) {
                h = (h xor v.toLong()) * 1099511628211L
            }
            fun mixStr(s: String) {
                mixInt(s.length)
                mixInt(s.hashCode())
            }
            mixStr(context.worktreeRootPath)
            mixStr(context.projectRootPath)
            mixInt(context.diffFiles.size)
            for (stat in context.diffFiles) {
                mixStr(stat.path)
                mixStr(stat.oldPath)
                mixStr(stat.status)
                mixInt(stat.additions)
                mixInt(stat.deletions)
                mixInt(if (stat.binary) 1 else 0)
            }
            mixInt(context.worktreeFiles.size)
            for (path in context.worktreeFiles) {
                mixStr(path)
            }

            val roots = ArrayList<String>(2)
            val normWtRoot = normalizeFilePath(context.worktreeRootPath).trimEnd('/')
            if (normWtRoot.isNotEmpty()) roots.add(normWtRoot)
            val normProjRoot = normalizeFilePath(context.projectRootPath).trimEnd('/')
            if (normProjRoot.isNotEmpty() && normProjRoot != normWtRoot) roots.add(normProjRoot)

            val diffCap = context.diffFiles.size
            val normalizedDiffList = ArrayList<IndexedDiffFileEntry>(diffCap)
            val exactDiffByNorm = HashMap<String, DiffFileStat>(diffCap)
            val lowerDiffByNorm = HashMap<String, DiffFileStat>(diffCap)
            val diffByExactBase = HashMap<String, DiffFileStat>(diffCap)
            val diffByLowerBase = HashMap<String, DiffFileStat>(diffCap)
            val seenDiffExactBase = HashSet<String>(diffCap)
            val seenDiffLowerBase = HashSet<String>(diffCap)
            val diffEntriesByLowerBase = HashMap<String, MutableList<IndexedDiffFileEntry>>(diffCap)

            for (stat in context.diffFiles) {
                val norm = normalizeFilePath(stat.path)
                if (norm.isEmpty()) continue
                val base = norm.substringAfterLast('/')
                val lowerNorm = norm.lowercase()
                val lowerBase = base.lowercase()
                val entry = IndexedDiffFileEntry(stat = stat, normPath = norm, baseName = base)
                normalizedDiffList.add(entry)
                if (!exactDiffByNorm.containsKey(norm)) exactDiffByNorm[norm] = stat
                if (!lowerDiffByNorm.containsKey(lowerNorm)) lowerDiffByNorm[lowerNorm] = stat
                if (base.isNotEmpty()) {
                    if (seenDiffExactBase.add(base)) {
                        diffByExactBase[base] = stat
                    } else {
                        diffByExactBase.remove(base)
                    }
                    if (seenDiffLowerBase.add(lowerBase)) {
                        diffByLowerBase[lowerBase] = stat
                    } else {
                        diffByLowerBase.remove(lowerBase)
                    }
                    diffEntriesByLowerBase.getOrPut(lowerBase) { ArrayList(1) }.add(entry)
                }
            }

            val wtCap = context.worktreeFiles.size
            val normalizedWtList = ArrayList<IndexedWorktreeFileEntry>(wtCap)
            val exactWtByNorm = HashMap<String, String>(wtCap)
            val lowerWtByNorm = HashMap<String, String>(wtCap)
            val wtByExactBase = HashMap<String, String>(wtCap)
            val wtByLowerBase = HashMap<String, String>(wtCap)
            val seenWtExactBase = HashSet<String>(wtCap)
            val seenWtLowerBase = HashSet<String>(wtCap)
            val wtEntriesByLowerBase = HashMap<String, MutableList<IndexedWorktreeFileEntry>>(wtCap)

            for (raw in context.worktreeFiles) {
                val norm = normalizeFilePath(raw)
                if (norm.isEmpty()) continue
                val base = norm.substringAfterLast('/')
                val lowerNorm = norm.lowercase()
                val lowerBase = base.lowercase()
                val entry = IndexedWorktreeFileEntry(rawPath = raw, normPath = norm, baseName = base)
                normalizedWtList.add(entry)
                if (!exactWtByNorm.containsKey(norm)) exactWtByNorm[norm] = raw
                if (!lowerWtByNorm.containsKey(lowerNorm)) lowerWtByNorm[lowerNorm] = raw
                if (base.isNotEmpty()) {
                    if (seenWtExactBase.add(base)) {
                        wtByExactBase[base] = raw
                    } else {
                        wtByExactBase.remove(base)
                    }
                    if (seenWtLowerBase.add(lowerBase)) {
                        wtByLowerBase[lowerBase] = raw
                    } else {
                        wtByLowerBase.remove(lowerBase)
                    }
                    wtEntriesByLowerBase.getOrPut(lowerBase) { ArrayList(1) }.add(entry)
                }
            }

            return MarkdownFileLookupIndex(
                contextKeyHash = h,
                normalizedRoots = roots,
                exactDiffByNorm = exactDiffByNorm,
                lowerDiffByNorm = lowerDiffByNorm,
                diffByExactBase = diffByExactBase,
                diffByLowerBase = diffByLowerBase,
                diffEntriesByLowerBase = diffEntriesByLowerBase,
                normalizedDiffList = normalizedDiffList,
                exactWtByNorm = exactWtByNorm,
                lowerWtByNorm = lowerWtByNorm,
                wtByExactBase = wtByExactBase,
                wtByLowerBase = wtByLowerBase,
                wtEntriesByLowerBase = wtEntriesByLowerBase,
                normalizedWtList = normalizedWtList,
            )
        }
    }
}

data class ParsedFileLink(
    val rawUrl: String,
    val decodedPath: String,
    val relativePath: String,
    val fileName: String,
    val displayPath: String,
    val lineStart: Int? = null,
    val lineEnd: Int? = null,
    val column: Int? = null,
    val matchedDiffFile: DiffFileStat? = null,
    val matchedWorktreePath: String? = null,
) {
    val lineSuffix: String
        get() = when {
            lineStart != null && lineEnd != null && lineEnd != lineStart -> ":$lineStart-$lineEnd"
            lineStart != null -> ":$lineStart"
            else -> ""
        }

    val copyTarget: String
        get() = displayPath + lineSuffix

    val attachPath: String
        get() = matchedDiffFile?.path?.takeIf { it.isNotBlank() }
            ?: matchedWorktreePath?.takeIf { it.isNotBlank() }
            ?: relativePath.ifBlank { displayPath }
}

sealed class MarkdownLinkTarget {
    data class WebUrl(val url: String) : MarkdownLinkTarget()
    data class DeepLink(val url: String) : MarkdownLinkTarget()
    data class FileLink(val file: ParsedFileLink) : MarkdownLinkTarget()
    data class AnchorLink(val slug: String) : MarkdownLinkTarget()
}

/**
 * Pure Kotlin UTF-8 percent-decoder (zero `java.*` / `android.*` imports).
 * Handles multi-byte UTF-8 sequences cleanly and preserves stray `%` characters verbatim.
 */
fun percentDecodeUtf8(raw: String): String {
    if (!raw.contains('%')) return raw
    val out = StringBuilder(raw.length)
    var byteBuf = ByteArray(16)
    var byteLen = 0

    fun flushBytes() {
        if (byteLen > 0) {
            out.append(byteBuf.decodeToString(startIndex = 0, endIndex = byteLen))
            byteLen = 0
        }
    }

    var i = 0
    while (i < raw.length) {
        if (raw[i] == '%' && i + 2 < raw.length) {
            val hi = hexDigitValue(raw[i + 1])
            val lo = hexDigitValue(raw[i + 2])
            if (hi >= 0 && lo >= 0) {
                if (byteLen == byteBuf.size) {
                    byteBuf = byteBuf.copyOf(byteBuf.size * 2)
                }
                byteBuf[byteLen++] = ((hi shl 4) or lo).toByte()
                i += 3
                continue
            }
        }
        flushBytes()
        out.append(raw[i])
        i++
    }
    flushBytes()
    return out.toString()
}

private fun hexDigitValue(c: Char): Int = when (c) {
    in '0'..'9' -> c - '0'
    in 'a'..'f' -> c - 'a' + 10
    in 'A'..'F' -> c - 'A' + 10
    else -> -1
}

fun parseMarkdownLinkTarget(
    rawDest: String,
    context: MarkdownLinkContext = MarkdownLinkContext.Empty,
): MarkdownLinkTarget? {
    var dest = rawDest.trim()
    if (dest.startsWith("<") && dest.endsWith(">") && dest.length >= 2) {
        dest = dest.substring(1, dest.length - 1).trim()
    }
    if (dest.isEmpty()) return null
    if (dest.startsWith("#")) {
        val rawSlug = dest.substring(1).trim()
        if (rawSlug.isEmpty()) return null
        val decodedSlug = percentDecodeUtf8(rawSlug).trim().lowercase()
        return if (decodedSlug.isNotEmpty()) MarkdownLinkTarget.AnchorLink(decodedSlug) else null
    }

    if (dest.startsWith("http://", ignoreCase = true) ||
        dest.startsWith("https://", ignoreCase = true) ||
        dest.startsWith("mailto:", ignoreCase = true)
    ) {
        return MarkdownLinkTarget.WebUrl(dest)
    }
    if (dest.startsWith("www.", ignoreCase = true) &&
        dest.substring(4).substringBefore('/').substringBefore('?').substringBefore('#').contains('.')
    ) {
        return MarkdownLinkTarget.WebUrl("https://$dest")
    }
    if (dest.startsWith("skein://", ignoreCase = true)) {
        return MarkdownLinkTarget.DeepLink(dest)
    }
    if (dest.startsWith("file://", ignoreCase = true)) {
        val parsed = parseFileLinkInternal(rawUrl = dest, isFileUri = true, context = context)
        return parsed?.let { MarkdownLinkTarget.FileLink(it) }
    }

    // Reject non-file URI schemes (e.g. javascript:, data:, tel:, ftp://) while preserving Windows drives (C:/) and file:line refs
    if (isUnsupportedUriScheme(dest)) {
        return null
    }

    val parsed = parseFileLinkInternal(rawUrl = dest, isFileUri = false, context = context)
    return parsed?.let { MarkdownLinkTarget.FileLink(it) }
}

fun resolveInlineCodeFileLink(
    code: String,
    context: MarkdownLinkContext = MarkdownLinkContext.Empty,
): ParsedFileLink? {
    val trimmed = code.trim()
    if (trimmed.isEmpty()) return null
    if (trimmed.any { it.isWhitespace() }) return null
    val candidate = if (trimmed[0] == '@') trimmed.substring(1) else trimmed
    if (candidate.isEmpty() || candidate[0] == '@' || candidate[0] == '-') return null
    if (candidate.startsWith("http://", ignoreCase = true) ||
        candidate.startsWith("https://", ignoreCase = true) ||
        candidate.startsWith("mailto:", ignoreCase = true) ||
        candidate.startsWith("skein://", ignoreCase = true) ||
        candidate.startsWith("file://", ignoreCase = true)
    ) {
        return null
    }
    // Reject single-segment slash commands like /plan or /compact
    if (candidate.startsWith("/") && candidate.indexOf('/', startIndex = 1) < 0) return null
    if (candidate.any { it in INLINE_CODE_FORBIDDEN_CHARS }) return null

    // Fast O(1) gate before URI regexes or lookupIndex: reject ordinary identifiers (`true`, `id`, `LazyColumn`, `v1.2.3`)
    val hasPathSeparator = candidate.contains('/') || candidate.contains('\\')
    val hasFastExt = hasFastRecognizedFileExtension(candidate)
    if (!hasPathSeparator && !hasFastExt) return null

    if (isUnsupportedUriScheme(candidate)) return null

    val parsed = parseFileLinkInternal(rawUrl = candidate, isFileUri = false, context = context) ?: return null
    val pathOnly = parsed.decodedPath
    if (pathOnly.isBlank() || pathOnly == "." || pathOnly == ".." || pathOnly.endsWith("/")) return null

    if (parsed.matchedDiffFile != null || parsed.matchedWorktreePath != null) {
        return parsed
    }

    val hasExplicitLine = parsed.lineStart != null
    if (!hasPathSeparator && !hasExplicitLine) return null
    if (looksLikeBareDomainPath(candidate)) return null

    if (!hasRecognizedFileExtension(parsed.fileName)) return null
    return parsed
}

private fun hasFastRecognizedFileExtension(candidate: String): Boolean {
    if (!candidate.contains('.')) return false
    val lastSlash = maxOf(candidate.lastIndexOf('/'), candidate.lastIndexOf('\\'))
    var tail = if (lastSlash >= 0) candidate.substring(lastSlash + 1) else candidate
    if (tail.isEmpty()) return false
    val hashIdx = tail.indexOf('#')
    if (hashIdx > 0) {
        val beforeHash = tail.substring(0, hashIdx)
        if (hasRecognizedFileExtension(beforeHash)) return true
    }
    val colonIdx = tail.indexOf(':')
    if (colonIdx > 0) {
        tail = tail.substring(0, colonIdx)
    }
    if (tail.contains('%')) {
        tail = percentDecodeUtf8(tail)
    }
    return hasRecognizedFileExtension(tail)
}

private fun looksLikeBareDomainPath(raw: String): Boolean {
    if (raw.startsWith("/") || raw.startsWith("./") || raw.startsWith("../") || raw.startsWith(".")) return false
    if (raw.length >= 2 && raw[0].isLetter() && raw[1] == ':') return false
    val norm = raw.replace('\\', '/')
    val slashIdx = norm.indexOf('/')
    if (slashIdx <= 0) return false
    val firstSeg = norm.substring(0, slashIdx)
    val hostOnly = firstSeg.substringBefore(':')
    if (!hostOnly.contains('.')) return false
    val labels = hostOnly.split('.')
    if (labels.size < 2) return false
    if (labels.any { label ->
            label.isEmpty() ||
                label.startsWith('-') ||
                label.endsWith('-') ||
                label.any { c -> !(c in 'a'..'z' || c in 'A'..'Z' || c in '0'..'9' || c == '-') }
        }
    ) {
        return false
    }
    val tld = labels.last().lowercase()
    return tld in COMMON_BARE_DOMAIN_TLDS
}

private val COMMON_BARE_DOMAIN_TLDS = setOf(
    "com", "org", "net", "io", "dev", "app", "ai", "co", "edu", "gov",
    "gg", "me", "xyz", "cloud", "info", "biz", "site", "tech", "page",
    "cn", "uk", "de", "jp", "fr", "ca", "au", "eu", "int", "mil", "localhost",
)

fun formatFileLinkDisplayLabel(rawLabel: String, file: ParsedFileLink): String {
    val trimmed = rawLabel.trim()
    if (trimmed.isEmpty() || trimmed.startsWith("file://", ignoreCase = true)) {
        return file.fileName.ifBlank { file.displayPath } + file.lineSuffix
    }
    if (file.lineSuffix.isNotEmpty() && looksFilenameOrPathLike(trimmed) && !endsWithLineRef(trimmed)) {
        return trimmed + file.lineSuffix
    }
    return rawLabel
}

private fun looksFilenameOrPathLike(label: String): Boolean {
    if (label.any { it.isWhitespace() }) return false
    return label.contains('.') || label.contains('/') || label.contains('\\')
}

private fun endsWithLineRef(label: String): Boolean =
    LABEL_LINE_SUFFIX_REGEX.containsMatchIn(label)

private fun hasRecognizedFileExtension(fileName: String): Boolean {
    if (fileName.isBlank()) return false
    val dotIdx = fileName.lastIndexOf('.')
    if (dotIdx < 0 || dotIdx == fileName.lastIndex) return false
    val ext = fileName.substring(dotIdx + 1).lowercase()
    if (dotIdx == 0) {
        return ext == "env"
    }
    return ext in RECOGNIZED_FILE_EXTENSIONS
}

private data class LineRangeParse(
    val lineStart: Int? = null,
    val lineEnd: Int? = null,
    val column: Int? = null,
)

private fun parseFileLinkInternal(
    rawUrl: String,
    isFileUri: Boolean,
    context: MarkdownLinkContext,
): ParsedFileLink? {
    val hashIdx = rawUrl.indexOf('#')
    val candidateFragment = if (hashIdx >= 0) rawUrl.substring(hashIdx + 1).trim() else ""
    val treatHashAsFragment = hashIdx >= 0 && (
        isFileUri ||
            parseFragmentLineRange(candidateFragment).lineStart != null ||
            candidateFragment.isEmpty() ||
            (!hasRecognizedFileExtension(rawUrl.substringAfterLast('/')) &&
                hasRecognizedFileExtension(rawUrl.substring(0, hashIdx).substringAfterLast('/')))
        )
    val beforeHash = if (treatHashAsFragment) rawUrl.substring(0, hashIdx) else rawUrl
    val fragment = if (treatHashAsFragment) candidateFragment else ""

    // Drop optional query string on file:// URIs before decoding
    val withoutQuery = if (isFileUri) {
        val qIdx = beforeHash.indexOf('?')
        if (qIdx >= 0) beforeHash.substring(0, qIdx) else beforeHash
    } else {
        beforeHash
    }

    val rawPathPart = if (isFileUri) {
        var stripped = withoutQuery.substring("file://".length)
        if (stripped.startsWith("localhost/", ignoreCase = true)) {
            stripped = stripped.substring("localhost".length)
        }
        percentDecodeUtf8(stripped)
    } else {
        if (withoutQuery.contains('%')) percentDecodeUtf8(withoutQuery) else withoutQuery
    }

    var lineInfo = parseFragmentLineRange(fragment)
    var pathWithoutLine = rawPathPart
    if (lineInfo.lineStart == null) {
        val (strippedPath, suffixInfo) = stripPathLineSuffix(rawPathPart)
        pathWithoutLine = strippedPath
        lineInfo = suffixInfo
    }

    val normalizedPath = normalizeFilePath(pathWithoutLine)
    if (normalizedPath.isBlank()) return null

    val hasContextData = context.worktreeRootPath.isNotEmpty() ||
        context.projectRootPath.isNotEmpty() ||
        context.diffFiles.isNotEmpty() ||
        context.worktreeFiles.isNotEmpty()
    val index = if (hasContextData) context.lookupIndex else null

    val strippedRelative = if (index != null) {
        stripWorkspaceRootIndexed(normalizedPath, index.normalizedRoots)
    } else {
        ""
    }
    val initialRelative = when {
        strippedRelative.isNotEmpty() -> strippedRelative
        !isAbsolutePath(normalizedPath) -> normalizedPath.removePrefix("./")
        else -> ""
    }

    val fileName = normalizedPath.substringAfterLast('/').ifBlank { normalizedPath }

    val matchedDiff = if (index != null && index.normalizedDiffList.isNotEmpty()) {
        matchDiffFileIndexed(
            normRel = initialRelative,
            normDecoded = normalizedPath,
            fileName = fileName,
            index = index,
        )
    } else {
        null
    }
    val matchedWorktree = if (index != null && index.normalizedWtList.isNotEmpty()) {
        matchWorktreePathIndexed(
            normRel = initialRelative,
            normDecoded = normalizedPath,
            fileName = fileName,
            index = index,
        )
    } else {
        null
    }

    val resolvedRelative = when {
        initialRelative.contains('/') -> initialRelative
        matchedDiff != null -> normalizeFilePath(matchedDiff.path)
        matchedWorktree != null -> normalizeFilePath(matchedWorktree)
        else -> initialRelative
    }
    val displayPath = matchedDiff?.path?.takeIf { it.isNotBlank() }?.let(::normalizeFilePath)
        ?: matchedWorktree?.takeIf { it.isNotBlank() }?.let(::normalizeFilePath)
        ?: resolvedRelative.ifBlank { normalizedPath }

    val normalizedLineStart = lineInfo.lineStart
    val normalizedLineEnd = lineInfo.lineEnd
    val (finalStart, finalEnd) = if (
        normalizedLineStart != null &&
        normalizedLineEnd != null &&
        normalizedLineEnd < normalizedLineStart
    ) {
        normalizedLineEnd to normalizedLineStart
    } else {
        normalizedLineStart to normalizedLineEnd
    }

    return ParsedFileLink(
        rawUrl = rawUrl,
        decodedPath = normalizedPath,
        relativePath = resolvedRelative,
        fileName = fileName,
        displayPath = displayPath,
        lineStart = finalStart,
        lineEnd = finalEnd?.takeIf { it != finalStart },
        column = lineInfo.column,
        matchedDiffFile = matchedDiff,
        matchedWorktreePath = matchedWorktree,
    )
}

private fun parseFragmentLineRange(fragment: String): LineRangeParse {
    if (fragment.isEmpty()) return LineRangeParse()
    FRAGMENT_RANGE_REGEX.matchEntire(fragment)?.let { m ->
        val start = m.groupValues[1].toIntOrNull()?.takeIf { it > 0 } ?: return LineRangeParse()
        val col = m.groupValues[2].toIntOrNull()?.takeIf { it > 0 }
        val end = m.groupValues[3].toIntOrNull()?.takeIf { it > 0 }
        return LineRangeParse(lineStart = start, lineEnd = end, column = col)
    }
    FRAGMENT_LINE_COL_REGEX.matchEntire(fragment)?.let { m ->
        val start = m.groupValues[1].toIntOrNull()?.takeIf { it > 0 } ?: return LineRangeParse()
        val col = m.groupValues[2].toIntOrNull()?.takeIf { it > 0 }
        return LineRangeParse(lineStart = start, column = col)
    }
    return LineRangeParse()
}

private fun stripPathLineSuffix(rawPath: String): Pair<String, LineRangeParse> {
    if (rawPath.isEmpty()) return rawPath to LineRangeParse()
    // Protect Windows drive letter colon (e.g. C:/ or /C:/) from being parsed as a line suffix
    val safeStart = when {
        rawPath.length >= 2 && rawPath[0].isLetter() && rawPath[1] == ':' -> 2
        rawPath.length >= 3 && rawPath[0] == '/' && rawPath[1].isLetter() && rawPath[2] == ':' -> 3
        else -> 0
    }
    val tail = rawPath.substring(safeStart)
    val prefix = rawPath.substring(0, safeStart)

    PATH_SUFFIX_RANGE_REGEX.find(tail)?.let { m ->
        val start = m.groupValues[1].toIntOrNull()?.takeIf { it > 0 }
        val end = m.groupValues[2].toIntOrNull()?.takeIf { it > 0 }
        if (start != null && end != null && m.range.first > 0) {
            return (prefix + tail.substring(0, m.range.first)) to LineRangeParse(lineStart = start, lineEnd = end)
        }
    }
    PATH_SUFFIX_LINE_COL_REGEX.find(tail)?.let { m ->
        val start = m.groupValues[1].toIntOrNull()?.takeIf { it > 0 }
        val col = m.groupValues[2].toIntOrNull()?.takeIf { it > 0 }
        if (start != null && col != null && m.range.first > 0) {
            return (prefix + tail.substring(0, m.range.first)) to LineRangeParse(lineStart = start, column = col)
        }
    }
    PATH_SUFFIX_SINGLE_LINE_REGEX.find(tail)?.let { m ->
        val start = m.groupValues[1].toIntOrNull()?.takeIf { it > 0 }
        if (start != null && m.range.first > 0) {
            return (prefix + tail.substring(0, m.range.first)) to LineRangeParse(lineStart = start)
        }
    }
    return rawPath to LineRangeParse()
}

private fun normalizeFilePath(raw: String): String {
    if (raw.isBlank()) return ""
    var p = raw.trim()
    if (p.contains('\\')) {
        p = p.replace('\\', '/')
    }
    // Strip leading '/' before Windows drive letters: /C:/Users/... -> C:/Users/...
    if (p.length >= 3 && p[0] == '/' && p[1].isLetter() && p[2] == ':') {
        p = p.substring(1)
    }
    // Collapse duplicate internal slashes without regex allocations
    if (p.contains("//")) {
        val leadingSlash = p[0] == '/'
        val startIdx = if (leadingSlash) 1 else 0
        val sb = StringBuilder(p.length)
        if (leadingSlash) sb.append('/')
        var prevSlash = false
        for (idx in startIdx until p.length) {
            val c = p[idx]
            if (c == '/') {
                if (!prevSlash) {
                    sb.append('/')
                    prevSlash = true
                }
            } else {
                sb.append(c)
                prevSlash = false
            }
        }
        p = sb.toString()
    }
    while (p.startsWith("./") && p.length > 2) {
        p = p.substring(2)
    }
    if (p.length > 1 && p.endsWith("/") && !(p.length == 3 && p[0].isLetter() && p[1] == ':')) {
        p = p.trimEnd('/')
    }
    return p
}

private fun isAbsolutePath(normalized: String): Boolean =
    normalized.startsWith("/") || isWindowsDrivePath(normalized)

private fun isWindowsDrivePath(normalized: String): Boolean =
    normalized.length >= 2 && normalized[0].isLetter() && normalized[1] == ':'

private fun stripWorkspaceRootIndexed(
    normalizedPath: String,
    normalizedRoots: List<String>,
): String {
    for (cleanRoot in normalizedRoots) {
        if (cleanRoot.isEmpty()) continue
        val ignoreCase = isWindowsDrivePath(cleanRoot) || isWindowsDrivePath(normalizedPath)
        if (normalizedPath.length > cleanRoot.length &&
            normalizedPath.startsWith(cleanRoot, ignoreCase = ignoreCase) &&
            normalizedPath[cleanRoot.length] == '/'
        ) {
            return normalizedPath.substring(cleanRoot.length + 1)
        }
    }
    return ""
}

private fun hasPathSuffixIgnoreCase(fullPath: String, suffixPath: String): Boolean {
    if (suffixPath.isEmpty() || fullPath.length <= suffixPath.length) return false
    val slashIdx = fullPath.length - suffixPath.length - 1
    if (fullPath[slashIdx] != '/') return false
    return fullPath.regionMatches(
        thisOffset = slashIdx + 1,
        other = suffixPath,
        otherOffset = 0,
        length = suffixPath.length,
        ignoreCase = true,
    )
}

private fun matchDiffFileIndexed(
    normRel: String,
    normDecoded: String,
    fileName: String,
    index: MarkdownFileLookupIndex,
): DiffFileStat? {
    // 1. O(1) Exact normalized match
    if (normRel.isNotEmpty()) {
        index.exactDiffByNorm[normRel]?.let { return it }
        index.lowerDiffByNorm[normRel.lowercase()]?.let { return it }
    }
    index.exactDiffByNorm[normDecoded]?.let { return it }
    index.lowerDiffByNorm[normDecoded.lowercase()]?.let { return it }

    if (fileName.isEmpty()) return null
    val lowerFileName = fileName.lowercase()
    val candidates = index.diffEntriesByLowerBase[lowerFileName] ?: return null

    // 2. Zero-allocation suffix match scoped to matching-basename bucket
    if (normRel.isNotEmpty()) {
        var matched: DiffFileStat? = null
        var matchCount = 0
        for (entry in candidates) {
            if (hasPathSuffixIgnoreCase(entry.normPath, normRel) ||
                hasPathSuffixIgnoreCase(normRel, entry.normPath)
            ) {
                matched = entry.stat
                matchCount++
                if (matchCount > 1) break
            }
        }
        if (matchCount == 1) return matched
    }
    run {
        var bestStat: DiffFileStat? = null
        var bestLen = -1
        var bestTieCount = 0
        for (entry in candidates) {
            if (hasPathSuffixIgnoreCase(normDecoded, entry.normPath)) {
                val len = entry.normPath.length
                if (len > bestLen) {
                    bestLen = len
                    bestStat = entry.stat
                    bestTieCount = 1
                } else if (len == bestLen) {
                    bestTieCount++
                }
            }
        }
        if (bestLen >= 0 && bestTieCount == 1) {
            return bestStat
        }
    }

    // 3. O(1) Unique basename match
    index.diffByExactBase[fileName]?.let { return it }
    index.diffByLowerBase[lowerFileName]?.let { return it }
    return null
}

private fun matchWorktreePathIndexed(
    normRel: String,
    normDecoded: String,
    fileName: String,
    index: MarkdownFileLookupIndex,
): String? {
    // 1. O(1) Exact normalized match
    if (normRel.isNotEmpty()) {
        index.exactWtByNorm[normRel]?.let { return it }
        index.lowerWtByNorm[normRel.lowercase()]?.let { return it }
    }
    index.exactWtByNorm[normDecoded]?.let { return it }
    index.lowerWtByNorm[normDecoded.lowercase()]?.let { return it }

    if (fileName.isEmpty()) return null
    val lowerFileName = fileName.lowercase()
    val candidates = index.wtEntriesByLowerBase[lowerFileName] ?: return null

    // 2. Zero-allocation suffix match scoped to matching-basename bucket
    if (normRel.isNotEmpty()) {
        var matched: String? = null
        var matchCount = 0
        for (entry in candidates) {
            if (hasPathSuffixIgnoreCase(entry.normPath, normRel) ||
                hasPathSuffixIgnoreCase(normRel, entry.normPath)
            ) {
                matched = entry.rawPath
                matchCount++
                if (matchCount > 1) break
            }
        }
        if (matchCount == 1) return matched
    }
    run {
        var bestPath: String? = null
        var bestLen = -1
        var bestTieCount = 0
        for (entry in candidates) {
            if (hasPathSuffixIgnoreCase(normDecoded, entry.normPath)) {
                val len = entry.normPath.length
                if (len > bestLen) {
                    bestLen = len
                    bestPath = entry.rawPath
                    bestTieCount = 1
                } else if (len == bestLen) {
                    bestTieCount++
                }
            }
        }
        if (bestLen >= 0 && bestTieCount == 1) {
            return bestPath
        }
    }

    // 3. O(1) Unique basename match
    index.wtByExactBase[fileName]?.let { return it }
    index.wtByLowerBase[lowerFileName]?.let { return it }
    return null
}

private fun isUnsupportedUriScheme(raw: String): Boolean {
    val colonIdx = raw.indexOf(':')
    if (colonIdx <= 1) return false
    val scheme = raw.substring(0, colonIdx)
    if (!URI_SCHEME_NAME_REGEX.matches(scheme)) return false
    if (raw.startsWith("://", startIndex = colonIdx)) return true
    val afterColon = raw.substring(colonIdx)
    if (PATH_SUFFIX_ANY_LINE_REGEX.matches(afterColon)) {
        if (scheme.contains('.')) return false
        return scheme.lowercase() in KNOWN_NON_FILE_SCHEMES
    }
    return true
}

private val URI_SCHEME_NAME_REGEX = Regex("^[A-Za-z][A-Za-z0-9+.-]+$")
private val PATH_SUFFIX_ANY_LINE_REGEX = Regex("^:(?:[Ll]?\\d+-[Ll]?\\d+|\\d+:\\d+|[Ll]?\\d+)$")
private val KNOWN_NON_FILE_SCHEMES = setOf(
    "tel", "sms", "urn", "data", "javascript", "vbscript", "blob", "about", "cid", "mid", "geo", "sip", "sips",
)
private val MULTI_SLASH_REGEX = Regex("/{2,}")
private val FRAGMENT_RANGE_REGEX = Regex(
    "^[Ll]?(\\d+)(?:[Cc](\\d+))?(?:-[Ll]?(\\d+)(?:[Cc]\\d+)?)?$",
)
private val FRAGMENT_LINE_COL_REGEX = Regex("^[Ll]?(\\d+):(\\d+)$")
private val PATH_SUFFIX_RANGE_REGEX = Regex(":[Ll]?(\\d+)-[Ll]?(\\d+)$")
private val PATH_SUFFIX_LINE_COL_REGEX = Regex(":(\\d+):(\\d+)$")
private val PATH_SUFFIX_SINGLE_LINE_REGEX = Regex(":[Ll]?(\\d+)$")
private val LABEL_LINE_SUFFIX_REGEX = Regex("(?::[Ll]?\\d+(?:[-:]\\d+)?|#[Ll]?\\d+(?:-[Ll]?\\d+)?)$")

private val INLINE_CODE_FORBIDDEN_CHARS = setOf(
    '"', '\'', '<', '>', '*', '?', '|', '{', '}', '(', ')', '[', ']', ';', ',', '`',
)

fun fileExtensionLower(fileName: String): String {
    val clean = fileName.trim().replace('\\', '/').substringAfterLast('/')
    val dotIdx = clean.lastIndexOf('.')
    if (dotIdx <= 0 || dotIdx == clean.lastIndex) return ""
    return clean.substring(dotIdx + 1).lowercase()
}

fun isOfficeDeliverableExtension(fileName: String): Boolean =
    fileExtensionLower(fileName) in OFFICE_DELIVERABLE_EXTENSIONS

fun isSpreadsheetExtension(fileName: String): Boolean =
    fileExtensionLower(fileName) in SPREADSHEET_EXTENSIONS

fun isImageExtension(fileName: String): Boolean =
    fileExtensionLower(fileName) in IMAGE_EXTENSIONS

fun isDocumentPreviewExtension(fileName: String): Boolean =
    fileExtensionLower(fileName) in DOCUMENT_PREVIEW_EXTENSIONS

fun guessMimeTypeForPath(path: String): String = when (fileExtensionLower(path)) {
    "xlsx" -> "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
    "xls" -> "application/vnd.ms-excel"
    "xlsm" -> "application/vnd.ms-excel.sheet.macroEnabled.12"
    "ods" -> "application/vnd.oasis.opendocument.spreadsheet"
    "csv" -> "text/csv"
    "tsv" -> "text/tab-separated-values"
    "docx" -> "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
    "doc" -> "application/msword"
    "odt" -> "application/vnd.oasis.opendocument.text"
    "rtf" -> "application/rtf"
    "pptx" -> "application/vnd.openxmlformats-officedocument.presentationml.presentation"
    "ppt" -> "application/vnd.ms-powerpoint"
    "odp" -> "application/vnd.oasis.opendocument.presentation"
    "pdf" -> "application/pdf"
    "png" -> "image/png"
    "jpg", "jpeg" -> "image/jpeg"
    "webp" -> "image/webp"
    "gif" -> "image/gif"
    "bmp" -> "image/bmp"
    "md", "markdown", "mdx" -> "text/markdown"
    "txt" -> "text/plain"
    "json" -> "application/json"
    "mp3" -> "audio/mpeg"
    "mp4" -> "video/mp4"
    "zip" -> "application/zip"
    else -> "application/octet-stream"
}

fun formatFileSizeBytes(bytes: Long): String {
    if (bytes < 0L) return "0 B"
    if (bytes < 1024L) return "$bytes B"
    val kb = bytes / 1024.0
    if (kb < 1024.0) {
        val rounded = (kb * 10.0).toLong() / 10.0
        return if (rounded >= 100.0) "${rounded.toLong()} KB" else "$rounded KB"
    }
    val mb = kb / 1024.0
    if (mb < 1024.0) {
        val rounded = (mb * 10.0).toLong() / 10.0
        return "$rounded MB"
    }
    val gb = mb / 1024.0
    val rounded = (gb * 100.0).toLong() / 100.0
    return "$rounded GB"
}

private val SPREADSHEET_EXTENSIONS = setOf("xlsx", "xls", "xlsm", "ods", "csv", "tsv")
private val IMAGE_EXTENSIONS = setOf("png", "jpg", "jpeg", "webp", "gif", "bmp")
private val DOCUMENT_PREVIEW_EXTENSIONS = setOf("docx", "doc", "odt", "rtf", "md", "markdown", "mdx", "txt")
private val OFFICE_DELIVERABLE_EXTENSIONS = setOf(
    "xlsx", "xls", "xlsm", "ods", "csv", "tsv",
    "docx", "doc", "odt", "rtf",
    "pptx", "ppt", "odp",
    "pdf",
    "png", "jpg", "jpeg", "webp", "gif", "bmp",
)

private val RECOGNIZED_FILE_EXTENSIONS = setOf(
    "go", "kt", "kts", "swift", "java",
    "ts", "tsx", "js", "jsx", "mjs", "cjs",
    "py", "rs", "c", "cc", "cpp", "h", "hpp",
    "cs", "rb", "php", "sh", "bash", "zsh", "ps1",
    "sql", "json", "yaml", "yml", "toml", "xml",
    "md", "markdown", "mdx", "txt", "html", "css", "scss",
    "vue", "svelte", "proto", "gradle", "lua",
    "zig", "dart", "ex", "exs", "tf", "hcl",
    "ini", "conf", "env",
    "xlsx", "xls", "xlsm", "ods", "csv", "tsv",
    "docx", "doc", "odt", "rtf",
    "pptx", "ppt", "odp",
    "pdf",
    "png", "jpg", "jpeg", "webp", "gif", "bmp",
    "mp3", "mp4", "zip",
)

// -----------------------------------------------------------------------------
// Markdown Inline Image Extraction & Artifact Preview Matching (Pure KMP)
// Mirrors pkg/protocol/markdown_images.go
// -----------------------------------------------------------------------------

data class MarkdownImageRef(
    val rawUrl: String,
    val normalizedPath: String,
    val alt: String,
    val explicit: Boolean,
    val standalone: Boolean,
)

private val DISALLOWED_IMAGE_URI_SCHEMES = setOf(
    "http", "https", "mailto", "skein", "javascript", "data",
    "vbscript", "tel", "about", "blob", "ftp", "ftps", "ssh", "ws", "wss",
)

private val INLINE_IMAGE_FAST_EXTENSIONS = listOf(
    ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".svg",
)

private val BARE_PATH_STOP_CJK_PUNCT = setOf(
    '，', '。', '；', '：', '！', '？', '（', '）', '【', '】', '、', '“', '”', '‘', '’', '《', '》', '「', '」', '『', '』',
)

private val INLINE_CODE_IMAGE_FORBIDDEN_CHARS = setOf(
    ' ', '\t', '\r', '\n', '\u0000', '\'', '"', '`', '(', ')', '*', '?', '|', ';', '=', ',', '&', '!', '<', '>', '[', ']', '{', '}',
)

private val MENTIONED_ARTIFACT_TOKEN_REGEX = Regex(
    """(?<![A-Za-z0-9_])([A-Za-z0-9_.\-/\\]+?\.(?:md|markdown|mdx|txt|png|jpg|jpeg|webp|gif|bmp|xlsx|xls|xlsm|ods|csv|tsv|docx|doc|odt|rtf|pdf|pptx|ppt|odp))(?![A-Za-z0-9_])""",
    RegexOption.IGNORE_CASE,
)

private val EMBEDDED_PREVIEW_PATH_REGEX = Regex(
    """(?:file://[^\s"'`<>()\[\]{}|;，。；：！？（）【】、]+|(?:[A-Za-z]:[\\/]|/)[^\s"'`<>()\[\]{}|;，。；：！？（）【】、]+?\.(?:md|markdown|mdx|txt|png|jpg|jpeg|webp|gif|bmp|xlsx|xls|xlsm|ods|csv|tsv|docx|doc|odt|rtf|pdf|pptx|ppt|odp))""",
    RegexOption.IGNORE_CASE,
)

private fun isAsciiAlpha(c: Char): Boolean = c in 'a'..'z' || c in 'A'..'Z'

private fun isAsciiDigit(c: Char): Boolean = c in '0'..'9'

private fun isAsciiWhitespace(c: Char): Boolean = c == ' ' || c == '\t' || c == '\r' || c == '\n'

private fun hasDisallowedImageUriScheme(raw: String): Boolean {
    val colon = raw.indexOf(':')
    if (colon < 2) return false
    val scheme = raw.substring(0, colon)
    if (!isAsciiAlpha(scheme[0])) return false
    for (i in 1 until scheme.length) {
        val c = scheme[i]
        if (!isAsciiAlpha(c) && !isAsciiDigit(c) && c != '+' && c != '-' && c != '.') {
            return false
        }
    }
    val lower = scheme.lowercase()
    if (lower == "file") return false
    if (lower in DISALLOWED_IMAGE_URI_SCHEMES) return true
    return raw.startsWith("://", startIndex = colon)
}

private fun cleanSlashPath(raw: String): String {
    if (raw.isEmpty()) return "."
    val rooted = raw.startsWith("/")
    val parts = raw.split('/')
    val stack = ArrayList<String>(parts.size)
    for (seg in parts) {
        when {
            seg.isEmpty() || seg == "." -> continue
            seg == ".." -> {
                if (stack.isNotEmpty() && stack.last() != "..") {
                    stack.removeAt(stack.lastIndex)
                } else if (!rooted) {
                    stack.add("..")
                }
            }
            else -> stack.add(seg)
        }
    }
    return when {
        rooted -> "/" + stack.joinToString("/")
        stack.isEmpty() -> "."
        else -> stack.joinToString("/")
    }
}

private fun hasParentTraversalSegment(path: String): Boolean =
    path.replace('\\', '/').split('/').any { it == ".." }

private fun rawHasParentTraversal(raw: String): Boolean {
    var s = raw.trim()
    if (s.startsWith("<") && s.endsWith(">") && s.length >= 2) {
        s = s.substring(1, s.length - 1).trim()
    }
    val qOrHash = s.indexOfAny(charArrayOf('?', '#'))
    if (qOrHash >= 0) s = s.substring(0, qOrHash)
    if (s.startsWith("file://", ignoreCase = true)) {
        s = s.substring("file://".length)
        if (s.startsWith("localhost/", ignoreCase = true)) {
            s = s.substring("localhost".length)
        }
    }
    val decoded = if (s.contains('%')) percentDecodeUtf8(s) else s
    return hasParentTraversalSegment(decoded)
}

private fun isRestrictedAgentArtifactSubpath(path: String): Boolean {
    val segments = path.replace('\\', '/').lowercase().split('/')
    return segments.any { it == ".system_generated" || it == ".git" }
}

private fun stripAngleBracketsAndQueryFragment(raw: String): String {
    var s = raw.trim()
    if (s.startsWith("<") && s.endsWith(">") && s.length >= 2) {
        s = s.substring(1, s.length - 1).trim()
    }
    val isFileUri = s.startsWith("file://", ignoreCase = true)
    return stripImageQueryAndFragment(s, isFileUri).trim()
}

private fun stripImageQueryAndFragment(s: String, isFileUri: Boolean): String {
    for (i in 0 until s.length) {
        when (s[i]) {
            '?' -> {
                if (isFileUri) return s.substring(0, i)
                val prefix = s.substring(0, i)
                if (isInlineLinkImageExt(prefix) || !containsImageExtSegment(s.substring(i + 1))) {
                    return prefix
                }
            }
            '#' -> {
                val prefix = s.substring(0, i)
                val suffix = s.substring(i + 1)
                if (isInlineLinkImageExt(prefix)) return prefix
                if (isFileUri && !containsImageExtSegment(suffix)) return prefix
            }
        }
    }
    return s
}

private fun containsImageExtSegment(s: String): Boolean {
    if (s.isEmpty()) return false
    val qOrHash = s.indexOfAny(charArrayOf('?', '#'))
    val cand = if (qOrHash >= 0) s.substring(0, qOrHash) else s
    return isInlineLinkImageExt(cand)
}

private fun isCommonMarkAsciiPunct(c: Char): Boolean =
    c in '!'..'/' || c in ':'..'@' || c in '['..'`' || c in '{'..'~'

private fun isCommonMarkDestEscapable(c: Char): Boolean =
    c == ' ' || isCommonMarkAsciiPunct(c)

private fun isUncBackslashPath(s: String): Boolean {
    if (s.length < 5 || s[0] != '\\' || s[1] != '\\' || s[2] == '\\' || s[2] == '/' || isAsciiWhitespace(s[2])) {
        return false
    }
    return s.indexOfAny(charArrayOf('\\', '/'), startIndex = 2) > 2
}

private fun isWindowsBackslashPath(s: String): Boolean {
    if (s.length >= 3 && isAsciiAlpha(s[0]) && s[1] == ':' && s[2] == '\\') return true
    if (isUncBackslashPath(s)) return true
    if (s.startsWith(".\\") || s.startsWith("..\\")) return true
    if (!s.contains('/')) {
        for (i in 0 until s.length - 1) {
            if (s[i] == '\\' && !isCommonMarkDestEscapable(s[i + 1])) return true
        }
    }
    return false
}

private fun unescapeCommonMarkDest(s: String): String {
    if (!s.contains('\\')) return s
    val sb = StringBuilder(s.length)
    var i = 0
    while (i < s.length) {
        if (s[i] == '\\' && i + 1 < s.length && isCommonMarkDestEscapable(s[i + 1])) {
            sb.append(s[i + 1])
            i += 2
            continue
        }
        sb.append(s[i])
        i++
    }
    return sb.toString()
}

private fun safePercentDecodeNonFileUri(raw: String): String {
    if (!raw.contains('%')) return raw
    val sb = StringBuilder(raw.length)
    var i = 0
    while (i < raw.length) {
        if (raw[i] == '%' && i + 2 < raw.length) {
            val hi = hexDigitValue(raw[i + 1])
            val lo = hexDigitValue(raw[i + 2])
            if (hi >= 0 && lo >= 0) {
                val value = (hi shl 4) or lo
                if (value == ' '.code || value == '('.code || value == ')'.code ||
                    value == '['.code || value == ']'.code || value == '#'.code || value == '+'.code
                ) {
                    sb.append(value.toChar())
                    i += 3
                    continue
                }
                if (value >= 0x80) {
                    var j = i
                    var buf = ByteArray(16)
                    var len = 0
                    while (j + 2 < raw.length && raw[j] == '%') {
                        val h = hexDigitValue(raw[j + 1])
                        val l = hexDigitValue(raw[j + 2])
                        if (h < 0 || l < 0) break
                        val v = (h shl 4) or l
                        if (v < 0x80) break
                        if (len == buf.size) buf = buf.copyOf(buf.size * 2)
                        buf[len++] = v.toByte()
                        j += 3
                    }
                    if (len > 0) {
                        val decoded = runCatching {
                            buf.decodeToString(startIndex = 0, endIndex = len, throwOnInvalidSequence = true)
                        }.getOrNull()
                        if (decoded != null) {
                            sb.append(decoded)
                            i = j
                            continue
                        }
                    }
                }
            }
        }
        sb.append(raw[i])
        i++
    }
    return sb.toString()
}

/**
 * Strips optional `<...>` wrappers, `file://` / `file://localhost/` schemes, query/fragment
 * suffixes, leading slashes before Windows drive letters, CommonMark destination escapes, and
 * safe percent-encoding, returning a clean slash-separated path (preserving UNC `//server/share`
 * and literal `#` inside local filenames). External non-file URI schemes return `null`.
 */
fun normalizeImageReferenceUrl(raw: String): String? =
    normalizeImageReferenceUrlInternal(raw, isLiteralLocalPath = false)

private fun normalizeImageReferenceUrlInternal(raw: String, isLiteralLocalPath: Boolean): String? {
    var s = raw.trim()
    if (s.isEmpty() || s.indexOfAny(charArrayOf('\r', '\n', '\u0000')) >= 0) {
        return null
    }
    if (!isLiteralLocalPath && s.startsWith("<") && s.endsWith(">") && s.length >= 2) {
        s = s.substring(1, s.length - 1).trim()
    }
    if (s.isEmpty() || s.startsWith("#")) {
        return null
    }
    if (hasDisallowedImageUriScheme(s)) {
        return null
    }

    val isFileUri = s.startsWith("file://", ignoreCase = true)
    if (!isFileUri && s.startsWith("file:", ignoreCase = true)) {
        return null
    }

    s = stripImageQueryAndFragment(s, isFileUri)
    if (s.isEmpty()) return null

    if (isFileUri) {
        var rest = s.substring("file://".length)
        if (!isLiteralLocalPath && !isWindowsBackslashPath(rest.removePrefix("/"))) {
            rest = unescapeCommonMarkDest(rest)
        }
        rest = when {
            rest.startsWith("localhost/", ignoreCase = true) -> rest.substring("localhost".length)
            rest.startsWith("//") && rest.length > 2 && rest[2] != '/' -> rest
            rest.startsWith("/") -> rest
            rest.length >= 2 && isAsciiAlpha(rest[0]) && rest[1] == ':' -> rest
            else -> "//$rest"
        }
        s = percentDecodeUtf8(rest)
    } else {
        val winBs = isWindowsBackslashPath(s)
        if (!isLiteralLocalPath && !winBs) {
            s = unescapeCommonMarkDest(s)
            s = safePercentDecodeNonFileUri(s)
        }
    }

    s = s.trim().replace('\\', '/')
    if (s.isEmpty() || s == "/") return null

    // Preserve UNC prefix "//server/share/..."
    if (s.length >= 3 && s[0] == '/' && s[1] == '/' && s[2] != '/') {
        val without = s.substring(2)
        val slash = without.indexOf('/')
        if (slash <= 0) return null
        val host = without.substring(0, slash)
        val tail = without.substring(slash)
        val cleanedTail = cleanSlashPath(tail)
        if (cleanedTail.isEmpty() || cleanedTail == "." || cleanedTail == "/") return null
        val rootedTail = if (cleanedTail.startsWith("/")) cleanedTail else "/$cleanedTail"
        return "//$host$rootedTail"
    }

    // Strip leading slash before Windows drive letters: "/C:/Users/..." -> "C:/Users/...".
    if (s.length >= 3 && s[0] == '/' && isAsciiAlpha(s[1]) && s[2] == ':' && (s.length == 3 || s[3] == '/')) {
        s = s.substring(1)
    }

    if (s.length >= 2 && isAsciiAlpha(s[0]) && s[1] == ':' && (s.length == 2 || s[2] == '/')) {
        val drive = s.substring(0, 2)
        val rest = s.substring(2)
        if (rest.isEmpty() || rest == "/") return null
        val cleanedRest = cleanSlashPath(rest).let { if (it.startsWith("/")) it else "/$it" }
        return drive + cleanedRest
    }

    val cleaned = cleanSlashPath(s)
    if (cleaned.isEmpty() || cleaned == "." || cleaned == "/") return null
    return cleaned
}

/**
 * Reports whether [rawPath] points inside a known local agent artifact directory
 * (`~/.gemini/antigravity-cli/brain/` or `~/.gemini/antigravity/brain/`).
 */
fun isAgentArtifactSubpath(rawPath: String): Boolean {
    val norm = normalizeImageReferenceUrl(rawPath) ?: return false
    val lower = norm.lowercase()
    return lower.contains("/.gemini/antigravity-cli/brain/") ||
        lower.contains("/.gemini/antigravity/brain/")
}

/**
 * Resolves a Markdown image destination into a safe fetch path accepted by the host daemon's
 * `workspace.read_file` endpoint (workspace-relative path, or an allowed previewable image
 * inside `~/.gemini/antigravity-cli/brain/` or `~/.gemini/antigravity/brain/`).
 * Blocks external URLs, `..` traversal, `.system_generated`, and arbitrary outside-workspace paths.
 */
fun resolveWorkspaceImageFetchPath(
    rawUrl: String,
    linkContext: MarkdownLinkContext = MarkdownLinkContext.Empty,
): String? {
    if (rawHasParentTraversal(rawUrl)) return null
    val norm = normalizeImageReferenceUrl(rawUrl) ?: return null
    if (hasParentTraversalSegment(norm)) return null

    val linkInput = stripAngleBracketsAndQueryFragment(rawUrl)
    val target = if (linkInput.isNotEmpty()) parseMarkdownLinkTarget(linkInput, linkContext) else null
    when (target) {
        is MarkdownLinkTarget.FileLink -> {
            val file = target.file
            if (file.matchedDiffFile != null || file.matchedWorktreePath != null || file.relativePath.isNotBlank()) {
                val attach = file.attachPath.trim()
                return if (attach.isBlank() || hasParentTraversalSegment(attach)) null else attach
            }
            if (isAgentArtifactSubpath(file.decodedPath) &&
                isImageExtension(file.decodedPath) &&
                !isRestrictedAgentArtifactSubpath(file.decodedPath)
            ) {
                return file.decodedPath
            }
            return null
        }
        is MarkdownLinkTarget.WebUrl,
        is MarkdownLinkTarget.DeepLink,
        is MarkdownLinkTarget.AnchorLink,
        -> return null
        null -> Unit
    }

    if (!isAbsolutePath(norm)) {
        val rel = norm.removePrefix("./")
        return if (rel.isBlank() || hasParentTraversalSegment(rel)) null else rel
    }
    if (isAgentArtifactSubpath(norm) && isImageExtension(norm) && !isRestrictedAgentArtifactSubpath(norm)) {
        return norm
    }
    return null
}

fun isCarouselFenceInfo(info: String): Boolean =
    info.trim().equals("carousel", ignoreCase = true)

fun extractCarouselImages(body: String): List<MarkdownImageRef> {
    if (body.isBlank() || !body.contains("![")) return emptyList()
    val lines = body.replace("\r\n", "\n").replace("\r", "\n").split('\n')
    val out = ArrayList<MarkdownImageRef>()

    var inNestedFence = false
    var nestedChar = '\u0000'
    var nestedLen = 0
    var nestedQuoteDepth = 0

    for (line in lines) {
        val (qDepth, _) = stripBlockquotePrefixForImageScan(line)
        if (inNestedFence && nestedQuoteDepth > 0 && qDepth < nestedQuoteDepth) {
            inNestedFence = false
            nestedChar = '\u0000'
            nestedLen = 0
            nestedQuoteDepth = 0
        }
        val fence = parseFlexibleFenceLineForImageScan(line)
        if (fence != null) {
            if (!inNestedFence) {
                inNestedFence = true
                nestedChar = fence.char
                nestedLen = fence.len
                nestedQuoteDepth = fence.quoteDepth
                continue
            }
            if (fence.quoteDepth == nestedQuoteDepth &&
                fence.char == nestedChar &&
                fence.len >= nestedLen &&
                fence.info.isEmpty()
            ) {
                inNestedFence = false
                nestedChar = '\u0000'
                nestedLen = 0
                nestedQuoteDepth = 0
                continue
            }
        }
        if (inNestedFence) continue

        val trimmed = line.trim()
        if (trimmed.isEmpty() || trimmed.startsWith("<!--")) continue
        var pos = 0
        while (pos < trimmed.length) {
            if (trimmed[pos] == '\\' && pos + 1 < trimmed.length) {
                pos += 2
                continue
            }
            if (trimmed[pos] == '`') {
                var ticks = 0
                while (pos + ticks < trimmed.length && trimmed[pos + ticks] == '`') ticks++
                val closeIdx = findClosingBackticksImageScan(trimmed, pos + ticks, ticks)
                pos = if (closeIdx >= 0) closeIdx + ticks else pos + ticks
                continue
            }
            if (trimmed[pos] == '!' && pos + 1 < trimmed.length && trimmed[pos + 1] == '[') {
                val parsed = parseMarkdownImageOrLinkAt(trimmed, pos + 1)
                if (parsed != null) {
                    val norm = normalizeImageReferenceUrl(parsed.dest)
                    if (norm != null) {
                        val alt = parsed.label.trim().ifEmpty { pathBaseName(norm) }
                        out.add(
                            MarkdownImageRef(
                                rawUrl = parsed.dest.trim(),
                                normalizedPath = norm,
                                alt = alt,
                                explicit = true,
                                standalone = true,
                            ),
                        )
                    }
                    pos = parsed.nextIndex
                    continue
                }
                pos += 2
                continue
            }
            pos++
        }
    }
    return out
}

private enum class MdImageLineKind {
    BLANK,
    FENCE,
    CAROUSEL,
    INDENTED_CODE,
    BLOCK_BOUNDARY,
    IMAGE_ONLY,
    PROSE,
}

private class ClassifiedMdImageLine(
    val kind: MdImageLineKind,
    val quoteDepth: Int = 0,
    val unquoted: String = "",
    val standaloneRefs: List<MarkdownImageRef> = emptyList(),
    val insideDetails: Boolean = false,
    var carouselBody: String = "",
)

private data class FlexibleFenceLine(
    val quoteDepth: Int,
    val char: Char,
    val len: Int,
    val info: String,
)

private fun stripBlockquotePrefixForImageScan(line: String): Pair<Int, String> {
    var depth = 0
    var rest = line
    while (true) {
        var i = 0
        while (i < rest.length && i < 3 && rest[i] == ' ') i++
        if (i < rest.length && rest[i] == '>') {
            depth++
            i++
            if (i < rest.length && rest[i] == ' ') i++
            rest = rest.substring(i)
        } else {
            break
        }
    }
    return depth to rest
}

private fun leadingIndentColumnsForImageScan(line: String): Int {
    var cols = 0
    for (c in line) {
        when (c) {
            ' ' -> cols++
            '\t' -> cols += 4 - (cols % 4)
            else -> return cols
        }
    }
    return cols
}

private fun parseFlexibleFenceLineForImageScan(line: String): FlexibleFenceLine? {
    val (qDepth, rest) = stripBlockquotePrefixForImageScan(line)
    val trimmed = rest.trimStart(' ', '\t')
    if (trimmed.length < 3) return null
    val ch = trimmed[0]
    if (ch != '`' && ch != '~') return null
    var len = 0
    while (len < trimmed.length && trimmed[len] == ch) len++
    if (len < 3) return null
    val info = trimmed.substring(len).trim()
    if (ch == '`' && info.contains('`')) return null
    return FlexibleFenceLine(qDepth, ch, len, info)
}

private fun isListItemLineForImageScan(afterQuotes: String): Boolean {
    val trimmed = afterQuotes.trimStart(' ', '\t')
    if (trimmed.length >= 2 && (trimmed[0] == '-' || trimmed[0] == '*' || trimmed[0] == '+') &&
        (trimmed[1] == ' ' || trimmed[1] == '\t')
    ) {
        return true
    }
    var i = 0
    while (i < trimmed.length && i < 9 && isAsciiDigit(trimmed[i])) i++
    return i > 0 && i + 1 < trimmed.length &&
        (trimmed[i] == '.' || trimmed[i] == ')') &&
        (trimmed[i + 1] == ' ' || trimmed[i + 1] == '\t')
}

private fun isAtxHeadingForImageScan(afterQuotes: String): Boolean {
    if (leadingIndentColumnsForImageScan(afterQuotes) >= 4) return false
    val trimmed = afterQuotes.trimStart(' ')
    var hashes = 0
    while (hashes < trimmed.length && hashes < 6 && trimmed[hashes] == '#') hashes++
    return hashes in 1..6 && (hashes == trimmed.length || trimmed[hashes] == ' ' || trimmed[hashes] == '\t')
}

private fun isHorizontalRuleForImageScan(trimmed: String): Boolean {
    if (trimmed.length < 3) return false
    var marker = '\u0000'
    var count = 0
    for (c in trimmed) {
        when (c) {
            ' ', '\t' -> continue
            '-', '*', '_' -> {
                if (marker == '\u0000') marker = c else if (marker != c) return false
                count++
            }
            else -> return false
        }
    }
    return count >= 3
}

private val IMAGE_SCAN_REF_DEF_REGEX = Regex(
    """^\s{0,3}\[([^\]^][^\]]*)]:\s*(?:<([^>\n]+)>|(\S+))(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*$""",
)
private val IMAGE_SCAN_REF_LABEL_ONLY_REGEX = Regex("""^\s{0,3}\[([^\]^][^\]]*)]:\s*$""")
private val IMAGE_SCAN_REF_CONT_REGEX = Regex(
    """^\s*(?:<([^>\n]+)>|(\S+))(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*$""",
)
private val IMAGE_SCAN_WHITESPACE_REGEX = Regex("\\s+")

private fun normalizeImageRefLabel(raw: String): String =
    raw.trim().replace(IMAGE_SCAN_WHITESPACE_REGEX, " ").lowercase()

private fun countDetailsTagDeltaOutsideCode(line: String): Pair<Int, Int> {
    if (!line.contains('<')) return 0 to 0
    var opens = 0
    var closes = 0
    var i = 0
    while (i < line.length) {
        val ch = line[i]
        if (ch == '\\' && i + 1 < line.length) {
            i += 2
            continue
        }
        if (ch == '`') {
            var ticks = 0
            while (i + ticks < line.length && line[i + ticks] == '`') ticks++
            val closeIdx = findClosingBackticksImageScan(line, i + ticks, ticks)
            i = if (closeIdx >= 0) closeIdx + ticks else i + ticks
            continue
        }
        if (ch == '<') {
            if (line.startsWith("</details", startIndex = i, ignoreCase = true)) {
                var p = i + 9
                while (p < line.length && (line[p] == ' ' || line[p] == '\t')) p++
                if (p < line.length && line[p] == '>') {
                    closes++
                    i = p + 1
                    continue
                }
            } else if (line.startsWith("<details", startIndex = i, ignoreCase = true)) {
                val after = i + 8
                if (after < line.length && (line[after] == '>' || line[after] == ' ' || line[after] == '\t')) {
                    val closeGt = line.indexOf('>', startIndex = after)
                    if (closeGt >= after) {
                        opens++
                        i = closeGt + 1
                        continue
                    }
                }
            }
        }
        i++
    }
    return opens to closes
}

private fun expandImageReferenceLinks(line: String, linkRefs: Map<String, String>): String {
    if (linkRefs.isEmpty() || !line.contains('[')) return line
    val out = StringBuilder(line.length + 16)
    var i = 0
    while (i < line.length) {
        val ch = line[i]
        if (ch == '\\' && i + 1 < line.length) {
            out.append(ch).append(line[i + 1])
            i += 2
            continue
        }
        if (ch == '`') {
            var ticks = 0
            while (i + ticks < line.length && line[i + ticks] == '`') ticks++
            val close = findClosingBackticksImageScan(line, i + ticks, ticks)
            val endSpan = if (close >= 0) close + ticks else i + ticks
            out.append(line, i, endSpan)
            i = endSpan
            continue
        }
        val isImage = ch == '!' && i + 1 < line.length && line[i + 1] == '['
        val bracketStart = if (isImage) i + 1 else i
        if (bracketStart < line.length && line[bracketStart] == '[') {
            if (!isImage && bracketStart + 1 < line.length && line[bracketStart + 1] == '^') {
                out.append(ch)
                i++
                continue
            }
            val inlineParsed = parseMarkdownImageOrLinkAt(line, bracketStart)
            if (inlineParsed != null) {
                out.append(line, i, inlineParsed.nextIndex)
                i = inlineParsed.nextIndex
                continue
            }
            var pos = bracketStart + 1
            var depth = 1
            var closeFirst = -1
            while (pos < line.length) {
                val c = line[pos]
                if (c == '\\' && pos + 1 < line.length) {
                    pos += 2
                    continue
                }
                if (c == '`') {
                    var ticks = 0
                    while (pos + ticks < line.length && line[pos + ticks] == '`') ticks++
                    val closeTick = findClosingBackticksImageScan(line, pos + ticks, ticks)
                    pos = if (closeTick >= 0) closeTick + ticks else pos + ticks
                    continue
                }
                if (c == '[') depth++
                else if (c == ']') {
                    depth--
                    if (depth == 0) {
                        closeFirst = pos
                        break
                    }
                }
                pos++
            }
            if (closeFirst > bracketStart + 1) {
                val label = line.substring(bracketStart + 1, closeFirst)
                if (closeFirst + 1 < line.length && line[closeFirst + 1] == '[') {
                    val closeSecond = line.indexOf(']', startIndex = closeFirst + 2)
                    if (closeSecond >= closeFirst + 2) {
                        val refRaw = line.substring(closeFirst + 2, closeSecond)
                        val dest = linkRefs[normalizeImageRefLabel(refRaw.ifBlank { label })]
                        if (dest != null) {
                            val wrappedDest = if (dest.any { it.isWhitespace() || it == '(' || it == ')' }) "<$dest>" else dest
                            if (isImage) out.append('!')
                            out.append('[').append(label).append("](").append(wrappedDest).append(')')
                            i = closeSecond + 1
                            continue
                        }
                    }
                }
                val nextCh = line.getOrNull(closeFirst + 1)
                if (nextCh != '(' && nextCh != '[') {
                    val dest = linkRefs[normalizeImageRefLabel(label)]
                    if (dest != null) {
                        val wrappedDest = if (dest.any { it.isWhitespace() || it == '(' || it == ')' }) "<$dest>" else dest
                        if (isImage) out.append('!')
                        out.append('[').append(label).append("](").append(wrappedDest).append(')')
                        i = closeFirst + 1
                        continue
                    }
                }
            }
        }
        out.append(ch)
        i++
    }
    return out.toString()
}

private val galleryImageRefsCache = BoundedLruCache<String, List<MarkdownImageRef>>(
    maxEntries = 128,
    maxTotalWeight = 2_097_152L,
    weightOf = { key, _ -> key.length },
)

internal fun clearMarkdownImageRefsCache() {
    galleryImageRefsCache.clear()
}

fun extractMarkdownImageRefs(markdown: String): List<MarkdownImageRef> =
    extractMarkdownImageRefsInternal(markdown, excludeDetails = false)

private fun extractMarkdownImageRefsInternal(
    markdown: String,
    excludeDetails: Boolean,
): List<MarkdownImageRef> {
    if (!mightContainMarkdownImageRef(markdown)) return emptyList()
    val lines = markdown.replace("\r\n", "\n").replace("\r", "\n").split('\n')

    // Fast pre-pass: collect [id]: url reference definitions outside code fences
    val linkRefs = LinkedHashMap<String, String>()
    val refDefLineFlags = BooleanArray(lines.size)
    run {
        var inFence = false
        var fenceChar = '\u0000'
        var fenceLen = 0
        var fenceQuoteDepth = 0
        var prevBlank = true
        var li = 0
        while (li < lines.size) {
            val rawLine = lines[li]
            val (qd, afterQuotes) = stripBlockquotePrefixForImageScan(rawLine)
            if (inFence && fenceQuoteDepth > 0 && qd < fenceQuoteDepth) {
                inFence = false
                fenceChar = '\u0000'
                fenceLen = 0
                fenceQuoteDepth = 0
            }
            val indentCols = leadingIndentColumnsForImageScan(afterQuotes)
            val fence = parseFlexibleFenceLineForImageScan(rawLine)
            if (!inFence && fence != null && indentCols < 4) {
                inFence = true
                fenceChar = fence.char
                fenceLen = fence.len
                fenceQuoteDepth = fence.quoteDepth
                prevBlank = false
                li++
                continue
            }
            if (inFence) {
                if (fence != null && fence.quoteDepth == fenceQuoteDepth &&
                    fence.char == fenceChar && fence.len >= fenceLen && fence.info.isEmpty() && indentCols <= 3
                ) {
                    inFence = false
                    fenceChar = '\u0000'
                    fenceLen = 0
                    fenceQuoteDepth = 0
                }
                prevBlank = false
                li++
                continue
            }
            val trimmed = afterQuotes.trim()
            if (trimmed.isEmpty()) {
                prevBlank = true
                li++
                continue
            }
            if (prevBlank && indentCols < 4 && afterQuotes.contains("]:")) {
                val m1 = IMAGE_SCAN_REF_DEF_REGEX.matchEntire(afterQuotes)
                if (m1 != null) {
                    val key = normalizeImageRefLabel(m1.groupValues[1])
                    val dest = (m1.groupValues[2].ifEmpty { m1.groupValues[3] }).trim()
                    if (key.isNotEmpty() && dest.isNotEmpty() && key !in linkRefs) {
                        linkRefs[key] = dest
                    }
                    refDefLineFlags[li] = true
                    prevBlank = true
                    li++
                    continue
                }
                val mLabel = IMAGE_SCAN_REF_LABEL_ONLY_REGEX.matchEntire(afterQuotes)
                if (mLabel != null && li + 1 < lines.size) {
                    val (_, nextAfterQuotes) = stripBlockquotePrefixForImageScan(lines[li + 1])
                    val mCont = IMAGE_SCAN_REF_CONT_REGEX.matchEntire(nextAfterQuotes)
                    if (mCont != null && nextAfterQuotes.isNotBlank() && !nextAfterQuotes.trimStart().startsWith("[")) {
                        val key = normalizeImageRefLabel(mLabel.groupValues[1])
                        val dest = (mCont.groupValues[1].ifEmpty { mCont.groupValues[2] }).trim()
                        if (key.isNotEmpty() && dest.isNotEmpty() && key !in linkRefs) {
                            linkRefs[key] = dest
                        }
                        refDefLineFlags[li] = true
                        refDefLineFlags[li + 1] = true
                        prevBlank = true
                        li += 2
                        continue
                    }
                }
            }
            prevBlank = false
            li++
        }
    }

    val classified = Array(lines.size) { ClassifiedMdImageLine(MdImageLineKind.BLANK) }

    var inFence = false
    var inCarousel = false
    var fenceChar = '\u0000'
    var fenceLen = 0
    var fenceQuoteDepth = 0
    var fenceIndent = 0
    var carouselStartIdx = -1
    var carouselInsideDetails = false
    val carouselBuf = ArrayList<String>()

    var canStartIndentedCode = true
    var inIndentedCode = false
    var inListContext = false
    var detailsDepth = 0

    fun flushCarousel() {
        if (carouselStartIdx >= 0 && carouselBuf.isNotEmpty() && !(excludeDetails && carouselInsideDetails)) {
            classified[carouselStartIdx].carouselBody = carouselBuf.joinToString("\n")
        }
        carouselStartIdx = -1
        carouselInsideDetails = false
        carouselBuf.clear()
    }

    for (i in lines.indices) {
        if (refDefLineFlags[i]) {
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.BLANK)
            canStartIndentedCode = true
            inIndentedCode = false
            continue
        }
        val line = lines[i]
        val (qDepth, afterQuotes) = stripBlockquotePrefixForImageScan(line)

        if (inFence && fenceQuoteDepth > 0 && qDepth < fenceQuoteDepth) {
            if (inCarousel) flushCarousel()
            inFence = false
            inCarousel = false
            fenceChar = '\u0000'
            fenceLen = 0
            fenceQuoteDepth = 0
            fenceIndent = 0
        }
        if (inFence && fenceIndent >= 4 && afterQuotes.trim().isNotEmpty() &&
            leadingIndentColumnsForImageScan(afterQuotes) < 2 && qDepth == fenceQuoteDepth
        ) {
            if (inCarousel) flushCarousel()
            inFence = false
            inCarousel = false
            fenceChar = '\u0000'
            fenceLen = 0
            fenceQuoteDepth = 0
            fenceIndent = 0
        }

        if (inFence) {
            val indentCols = leadingIndentColumnsForImageScan(afterQuotes)
            val fence = parseFlexibleFenceLineForImageScan(line)
            if (fence != null && fence.quoteDepth == fenceQuoteDepth &&
                fence.char == fenceChar && fence.len >= fenceLen && fence.info.isEmpty() &&
                indentCols <= fenceIndent + 3
            ) {
                if (inCarousel) flushCarousel()
                inFence = false
                inCarousel = false
                fenceChar = '\u0000'
                fenceLen = 0
                fenceQuoteDepth = 0
                fenceIndent = 0
                canStartIndentedCode = true
                inIndentedCode = false
                classified[i] = ClassifiedMdImageLine(MdImageLineKind.FENCE, qDepth)
                continue
            }
            if (inCarousel) {
                carouselBuf.add(if (linkRefs.isEmpty()) afterQuotes else expandImageReferenceLinks(afterQuotes, linkRefs))
                classified[i] = ClassifiedMdImageLine(MdImageLineKind.CAROUSEL, qDepth, insideDetails = detailsDepth > 0)
            } else {
                classified[i] = ClassifiedMdImageLine(MdImageLineKind.FENCE, qDepth, insideDetails = detailsDepth > 0)
            }
            continue
        }

        val trimmedRaw = afterQuotes.trim()
        if (trimmedRaw.isEmpty()) {
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.BLANK, qDepth, insideDetails = detailsDepth > 0)
            canStartIndentedCode = true
            inIndentedCode = false
            continue
        }

        val indentCols = leadingIndentColumnsForImageScan(afterQuotes)

        if ((canStartIndentedCode || inIndentedCode) && !inListContext && indentCols >= 4) {
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.INDENTED_CODE, qDepth, insideDetails = detailsDepth > 0)
            inIndentedCode = true
            canStartIndentedCode = false
            continue
        }
        inIndentedCode = false

        val fence = parseFlexibleFenceLineForImageScan(line)
        if (fence != null && (indentCols < 4 || inListContext)) {
            inFence = true
            fenceChar = fence.char
            fenceLen = fence.len
            fenceQuoteDepth = fence.quoteDepth
            fenceIndent = indentCols
            inCarousel = isCarouselFenceInfo(fence.info)
            if (inCarousel) {
                carouselStartIdx = i
                carouselInsideDetails = detailsDepth > 0
                carouselBuf.clear()
            }
            canStartIndentedCode = false
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.FENCE, qDepth, insideDetails = detailsDepth > 0)
            continue
        }

        val (detailsOpens, detailsCloses) = countDetailsTagDeltaOutsideCode(trimmedRaw)
        val lineInsideDetails = detailsDepth > 0 || detailsOpens > 0
        detailsDepth = (detailsDepth + detailsOpens - detailsCloses).coerceAtLeast(0)

        val trimmed = if (linkRefs.isEmpty()) trimmedRaw else expandImageReferenceLinks(trimmedRaw, linkRefs)

        if (indentCols < 2) {
            inListContext = false
        }

        if (isListItemLineForImageScan(afterQuotes)) {
            inListContext = true
            canStartIndentedCode = false
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.BLOCK_BOUNDARY, qDepth, trimmed, insideDetails = lineInsideDetails)
            continue
        }

        if (isAtxHeadingForImageScan(afterQuotes)) {
            canStartIndentedCode = true
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.BLOCK_BOUNDARY, qDepth, trimmed, insideDetails = lineInsideDetails)
            continue
        }

        if (indentCols < 4 && isHorizontalRuleForImageScan(trimmedRaw)) {
            canStartIndentedCode = true
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.BLOCK_BOUNDARY, qDepth, trimmed, insideDetails = lineInsideDetails)
            continue
        }

        if (trimmedRaw.startsWith("<!--")) {
            canStartIndentedCode = true
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.BLOCK_BOUNDARY, qDepth, trimmed, insideDetails = lineInsideDetails)
            continue
        }

        if (trimmedRaw.startsWith("|")) {
            canStartIndentedCode = false
            classified[i] = ClassifiedMdImageLine(MdImageLineKind.BLOCK_BOUNDARY, qDepth, trimmed, insideDetails = lineInsideDetails)
            continue
        }

        val standaloneImgs = parseStandaloneImageRefsLine(trimmed)
        if (standaloneImgs != null) {
            canStartIndentedCode = false
            classified[i] = ClassifiedMdImageLine(
                kind = MdImageLineKind.IMAGE_ONLY,
                quoteDepth = qDepth,
                unquoted = trimmed,
                standaloneRefs = standaloneImgs,
                insideDetails = lineInsideDetails,
            )
            continue
        }

        canStartIndentedCode = false
        classified[i] = ClassifiedMdImageLine(MdImageLineKind.PROSE, qDepth, trimmed, insideDetails = lineInsideDetails)
    }
    if (inCarousel) flushCarousel()

    val refs = ArrayList<MarkdownImageRef>()
    val indexByKey = HashMap<String, Int>(4)

    fun addRef(ref: MarkdownImageRef) {
        if (ref.normalizedPath.isEmpty()) return
        val key = imageRefDedupKey(ref.normalizedPath)
        val prevIdx = indexByKey[key]
        if (prevIdx != null) {
            val prev = refs[prevIdx]
            val mergedAlt = when {
                prev.alt.isEmpty() && ref.alt.isNotEmpty() -> ref.alt
                ref.explicit && ref.alt.isNotEmpty() && prev.alt == pathBaseName(prev.normalizedPath) -> ref.alt
                else -> prev.alt
            }
            refs[prevIdx] = prev.copy(
                explicit = prev.explicit || ref.explicit,
                standalone = prev.standalone || ref.standalone,
                alt = mergedAlt,
            )
            return
        }
        val normalizedRef = if (ref.alt.isEmpty()) ref.copy(alt = pathBaseName(ref.normalizedPath)) else ref
        indexByKey[key] = refs.size
        refs.add(normalizedRef)
    }

    fun isMixedParagraphImageLine(idx: Int): Boolean {
        val qd = classified[idx].quoteDepth
        var k = idx - 1
        while (k >= 0) {
            if (classified[k].quoteDepth != qd) break
            if (classified[k].kind == MdImageLineKind.PROSE) return true
            if (classified[k].kind != MdImageLineKind.IMAGE_ONLY) break
            k--
        }
        k = idx + 1
        while (k < classified.size) {
            if (classified[k].quoteDepth != qd) break
            if (classified[k].kind == MdImageLineKind.PROSE) return true
            if (classified[k].kind != MdImageLineKind.IMAGE_ONLY) break
            k++
        }
        return false
    }

    for (i in classified.indices) {
        val cl = classified[i]
        if (excludeDetails && cl.insideDetails) continue
        if (cl.carouselBody.isNotEmpty()) {
            extractCarouselImages(cl.carouselBody).forEach(::addRef)
        }
        when (cl.kind) {
            MdImageLineKind.BLANK, MdImageLineKind.FENCE, MdImageLineKind.CAROUSEL, MdImageLineKind.INDENTED_CODE -> continue
            MdImageLineKind.IMAGE_ONLY -> {
                val standalone = !isMixedParagraphImageLine(i)
                cl.standaloneRefs.forEach { r -> addRef(r.copy(standalone = standalone)) }
            }
            MdImageLineKind.BLOCK_BOUNDARY, MdImageLineKind.PROSE -> {
                if (cl.unquoted.isNotEmpty() && !cl.unquoted.startsWith("<!--")) {
                    scanInlineImageRefs(cl.unquoted, ::addRef)
                }
            }
        }
    }

    return refs
}

fun extractMarkdownGalleryImageRefs(markdown: String): List<MarkdownImageRef> {
    if (markdown.isBlank()) return emptyList()
    val cacheable = markdown.length <= MarkdownParser.PARSE_CACHE_MAX_INPUT_CHARS
    if (cacheable) {
        galleryImageRefsCache.get(markdown)?.let { return it }
    }
    val all = extractMarkdownImageRefsInternal(markdown, excludeDetails = true)
    val result = if (all.isEmpty()) emptyList() else all.filterNot { it.standalone }
    if (cacheable) {
        galleryImageRefsCache.put(markdown, result)
    }
    return result
}

private fun mightContainMarkdownImageRef(md: String): Boolean {
    if (md.length < 5) return false
    if (md.contains("![")) return true
    val lower = md.lowercase()
    return INLINE_IMAGE_FAST_EXTENSIONS.any { lower.contains(it) }
}

private fun isInlineLinkImageExt(path: String): Boolean =
    isImageExtension(path) || fileExtensionLower(path) == "svg"

private fun pathBaseName(slashPath: String): String =
    slashPath.substringAfterLast('/').ifEmpty { slashPath }

private fun imageRefDedupKey(normPath: String): String {
    val cleaned = normPath.removePrefix("./")
    return if (cleaned.length >= 2 && isAsciiAlpha(cleaned[0]) && cleaned[1] == ':') {
        cleaned.lowercase()
    } else {
        cleaned
    }
}

private fun parseImageScannerFenceLine(line: String): Pair<Char, Int>? {
    val trimmed = line.trimStart(' ')
    if (trimmed.length < 3) return null
    val ch = trimmed[0]
    if (ch != '`' && ch != '~') return null
    var len = 0
    while (len < trimmed.length && trimmed[len] == ch) len++
    if (len < 3) return null
    val info = trimmed.substring(len)
    if (ch == '`' && info.contains('`')) return null
    return ch to len
}

private data class ParsedImageLinkToken(
    val label: String,
    val dest: String,
    val nextIndex: Int,
)

private fun parseStandaloneImageRefsLine(trimmed: String): List<MarkdownImageRef>? {
    if (!trimmed.startsWith("![")) return null
    val out = ArrayList<MarkdownImageRef>()
    var parsedCount = 0
    var pos = 0
    while (pos < trimmed.length) {
        while (pos < trimmed.length && (trimmed[pos] == ' ' || trimmed[pos] == '\t')) pos++
        if (pos >= trimmed.length) break
        if (pos + 1 >= trimmed.length || trimmed[pos] != '!' || trimmed[pos + 1] != '[') {
            return null
        }
        val parsed = parseMarkdownImageOrLinkAt(trimmed, pos + 1) ?: return null
        parsedCount++
        val norm = normalizeImageReferenceUrl(parsed.dest)
        if (norm != null) {
            val alt = parsed.label.trim().ifEmpty { pathBaseName(norm) }
            out.add(
                MarkdownImageRef(
                    rawUrl = parsed.dest.trim(),
                    normalizedPath = norm,
                    alt = alt,
                    explicit = true,
                    standalone = true,
                ),
            )
        }
        pos = parsed.nextIndex
    }
    return if (parsedCount > 0) out else null
}

private fun scanExplicitImagesInLabel(label: String, emit: (MarkdownImageRef) -> Unit) {
    var i = 0
    while (i < label.length) {
        if (label[i] == '\\' && i + 1 < label.length) {
            i += 2
            continue
        }
        if (label[i] == '`') {
            var ticks = 0
            while (i + ticks < label.length && label[i + ticks] == '`') ticks++
            val closeIdx = findClosingBackticksImageScan(label, i + ticks, ticks)
            i = if (closeIdx >= 0) closeIdx + ticks else i + ticks
            continue
        }
        if (label[i] == '!' && i + 1 < label.length && label[i + 1] == '[') {
            val parsed = parseMarkdownImageOrLinkAt(label, i + 1)
            if (parsed != null) {
                val norm = normalizeImageReferenceUrl(parsed.dest)
                if (norm != null) {
                    val alt = parsed.label.trim().ifEmpty { pathBaseName(norm) }
                    emit(
                        MarkdownImageRef(
                            rawUrl = parsed.dest.trim(),
                            normalizedPath = norm,
                            alt = alt,
                            explicit = true,
                            standalone = false,
                        ),
                    )
                }
                i = parsed.nextIndex
                continue
            }
        }
        i++
    }
}

private fun scanInlineImageRefs(line: String, emit: (MarkdownImageRef) -> Unit) {
    var i = 0
    while (i < line.length) {
        val ch = line[i]

        // 0. Bare UNC path in prose: \\server\share\image.png
        if (ch == '\\' && i + 2 < line.length && line[i + 1] == '\\' && line[i + 2] != '\\' &&
            !isAsciiWhitespace(line[i + 2]) && (i == 0 || isBarePathBoundaryBefore(line[i - 1]))
        ) {
            val (token, endPos) = extractBareImageToken(line, i)
            if (token.isNotEmpty() && isUncBackslashPath(token)) {
                val norm = normalizeImageReferenceUrlInternal(token, isLiteralLocalPath = true)
                if (norm != null && isInlineLinkImageExt(norm)) {
                    emit(
                        MarkdownImageRef(
                            rawUrl = token,
                            normalizedPath = norm,
                            alt = pathBaseName(norm),
                            explicit = false,
                            standalone = false,
                        ),
                    )
                    i = endPos
                    continue
                }
            }
        }

        if (ch == '\\' && i + 1 < line.length) {
            i += 2
            continue
        }

        // 1. Inline code span: `path/to/image.png`
        if (ch == '`') {
            var ticks = 0
            while (i + ticks < line.length && line[i + ticks] == '`') ticks++
            val closeIdx = findClosingBackticksImageScan(line, i + ticks, ticks)
            if (closeIdx >= 0) {
                val code = line.substring(i + ticks, closeIdx).trim()
                if (isCandidateInlineCodeImage(code)) {
                    val isFile = code.startsWith("file://", ignoreCase = true)
                    val norm = normalizeImageReferenceUrlInternal(code, isLiteralLocalPath = !isFile)
                    if (norm != null && isInlineLinkImageExt(norm)) {
                        emit(
                            MarkdownImageRef(
                                rawUrl = code,
                                normalizedPath = norm,
                                alt = pathBaseName(norm),
                                explicit = false,
                                standalone = false,
                            ),
                        )
                    }
                }
                i = closeIdx + ticks
                continue
            }
            i += ticks
            continue
        }

        // 2. Inline Markdown image: ![alt](dest)
        if (ch == '!' && i + 1 < line.length && line[i + 1] == '[') {
            val parsed = parseMarkdownImageOrLinkAt(line, i + 1)
            if (parsed != null) {
                val norm = normalizeImageReferenceUrl(parsed.dest)
                if (norm != null) {
                    val alt = parsed.label.trim().ifEmpty { pathBaseName(norm) }
                    emit(
                        MarkdownImageRef(
                            rawUrl = parsed.dest.trim(),
                            normalizedPath = norm,
                            alt = alt,
                            explicit = true,
                            standalone = false,
                        ),
                    )
                }
                i = parsed.nextIndex
                continue
            }
        }

        // 3. Markdown link: [label](dest) — also extract explicit local images inside label
        if (ch == '[') {
            val parsed = parseMarkdownImageOrLinkAt(line, i)
            if (parsed != null) {
                if (parsed.label.contains("![")) {
                    scanExplicitImagesInLabel(parsed.label, emit)
                }
                val norm = normalizeImageReferenceUrl(parsed.dest)
                if (norm != null && isInlineLinkImageExt(norm)) {
                    val alt = cleanImageLinkLabel(parsed.label, norm)
                    emit(
                        MarkdownImageRef(
                            rawUrl = parsed.dest.trim(),
                            normalizedPath = norm,
                            alt = alt,
                            explicit = false,
                            standalone = false,
                        ),
                    )
                }
                i = parsed.nextIndex
                continue
            }
        }

        // 4. Angle-bracket file autolink: <file:///.../image.png>
        if (ch == '<') {
            val closeGt = line.indexOf('>', startIndex = i + 1)
            if (closeGt > i + 1) {
                val inner = line.substring(i + 1, closeGt).trim()
                if (inner.startsWith("file://", ignoreCase = true)) {
                    val norm = normalizeImageReferenceUrl(inner)
                    if (norm != null && isInlineLinkImageExt(norm)) {
                        emit(
                            MarkdownImageRef(
                                rawUrl = inner,
                                normalizedPath = norm,
                                alt = pathBaseName(norm),
                                explicit = false,
                                standalone = false,
                            ),
                        )
                        i = closeGt + 1
                        continue
                    }
                }
            }
        }

        // 5. Bare file:// URI in prose: file:///C:/Users/.../logo.png
        if ((ch == 'f' || ch == 'F') &&
            (i == 0 || isBarePathBoundaryBefore(line[i - 1])) &&
            line.startsWith("file://", startIndex = i, ignoreCase = true)
        ) {
            val (token, endPos) = extractBareImageToken(line, i)
            if (token.isNotEmpty()) {
                val norm = normalizeImageReferenceUrl(token)
                if (norm != null && isInlineLinkImageExt(norm)) {
                    emit(
                        MarkdownImageRef(
                            rawUrl = token,
                            normalizedPath = norm,
                            alt = pathBaseName(norm),
                            explicit = false,
                            standalone = false,
                        ),
                    )
                    i = endPos
                    continue
                }
            }
        }

        // 6. Bare local absolute Windows drive path (C:\...\foo.jpg) or POSIX path (/Users/.../foo.png)
        if (i == 0 || isBarePathBoundaryBefore(line[i - 1])) {
            val isWinAbs = isAsciiAlpha(ch) && i + 2 < line.length && line[i + 1] == ':' &&
                (line[i + 2] == '\\' || line[i + 2] == '/')
            val isPosixAbs = ch == '/' && i + 1 < line.length && line[i + 1] != '/' && !isAsciiWhitespace(line[i + 1])
            if (isWinAbs || isPosixAbs) {
                val (token, endPos) = extractBareImageToken(line, i)
                if (token.isNotEmpty() && token.replace('\\', '/').count { it == '/' } >= 2) {
                    val norm = normalizeImageReferenceUrlInternal(token, isLiteralLocalPath = true)
                    if (norm != null && isInlineLinkImageExt(norm)) {
                        emit(
                            MarkdownImageRef(
                                rawUrl = token,
                                normalizedPath = norm,
                                alt = pathBaseName(norm),
                                explicit = false,
                                standalone = false,
                            ),
                        )
                        i = endPos
                        continue
                    }
                }
            }
        }

        i++
    }
}

private fun isCandidateInlineCodeImage(code: String): Boolean {
    if (code.isEmpty() || code.length > 512) return false
    if (code.startsWith("@") || code.startsWith("-") || code.startsWith("#") ||
        code.startsWith("$") || code.startsWith("(") || code.startsWith(")")
    ) {
        return false
    }
    if (code.any {
            it == '\t' || it == '\r' || it == '\n' || it == '\u0000' ||
                it == '\'' || it == '"' || it == '`' || it == '*' || it == '?' ||
                it == '|' || it == '=' || it == ';' || it == ',' || it == '&' ||
                it == '!' || it == '<' || it == '>' || it == '[' || it == ']' ||
                it == '{' || it == '}'
        }
    ) {
        return false
    }
    if (code.contains("  ") || code.contains(" -")) return false
    var parenDepth = 0
    for (i in 0 until code.length) {
        when (code[i]) {
            '(' -> parenDepth++
            ')' -> {
                parenDepth--
                if (parenDepth < 0) return false
            }
            ' ' -> {
                if (parenDepth > 0) continue
                if (i + 1 < code.length && code[i + 1] == '(') continue
                val prefix = code.substring(0, i)
                if (!prefix.contains('/') && !prefix.contains('\\')) return false
                if (fileExtensionLower(prefix).isNotEmpty() && !prefix.endsWith('/') && !prefix.endsWith('\\')) {
                    return false
                }
            }
        }
    }
    return parenDepth == 0
}

private fun cleanImageLinkLabel(rawLabel: String, normPath: String): String {
    var trimmed = rawLabel.trim()
    if (trimmed.isEmpty() || trimmed.startsWith("file://", ignoreCase = true)) {
        return pathBaseName(normPath)
    }
    if (trimmed.startsWith("`") && trimmed.endsWith("`") && trimmed.length >= 2) {
        trimmed = trimmed.substring(1, trimmed.length - 1).trim()
    }
    return trimmed.ifEmpty { pathBaseName(normPath) }
}

private fun parseMarkdownImageOrLinkAt(input: String, startBracket: Int): ParsedImageLinkToken? {
    if (startBracket < 0 || startBracket >= input.length || input[startBracket] != '[') return null
    var pos = startBracket + 1
    var depth = 1
    while (pos < input.length) {
        val ch = input[pos]
        if (ch == '\\' && pos + 1 < input.length) {
            pos += 2
            continue
        }
        if (ch == '`') {
            var ticks = 0
            while (pos + ticks < input.length && input[pos + ticks] == '`') ticks++
            val closeTick = findClosingBackticksImageScan(input, pos + ticks, ticks)
            pos = if (closeTick >= 0) closeTick + ticks else pos + ticks
            continue
        }
        if (ch == '[') {
            depth++
        } else if (ch == ']') {
            depth--
            if (depth == 0) break
        }
        pos++
    }
    if (depth != 0 || pos >= input.length) return null
    val labelEnd = pos
    if (labelEnd + 1 >= input.length || input[labelEnd + 1] != '(') return null

    var dStart = labelEnd + 2
    while (dStart < input.length && (input[dStart] == ' ' || input[dStart] == '\t')) dStart++
    if (dStart >= input.length) return null

    if (input[dStart] == '<') {
        var closeGt = dStart + 1
        while (closeGt < input.length) {
            if (input[closeGt] == '\\' && closeGt + 1 < input.length) {
                closeGt += 2
                continue
            }
            if (input[closeGt] == '>') break
            if (input[closeGt] == '\n' || input[closeGt] == '\r') return null
            closeGt++
        }
        if (closeGt >= input.length || input[closeGt] != '>') return null
        val dest = input.substring(dStart + 1, closeGt).trim()
        if (dest.isEmpty()) return null
        val endPos = skipOptionalImageLinkTitleAndClose(input, closeGt + 1)
        if (endPos < 0) return null
        return ParsedImageLinkToken(input.substring(startBracket + 1, labelEnd), dest, endPos)
    }

    var p = dStart
    var parenDepth = 0
    while (p < input.length) {
        val ch = input[p]
        if (ch == '\\' && p + 1 < input.length) {
            p += 2
            continue
        }
        if (ch == ' ' || ch == '\t') break
        if (ch == '(') {
            parenDepth++
        } else if (ch == ')') {
            if (parenDepth == 0) break
            parenDepth--
        }
        p++
    }
    val dest = input.substring(dStart, p).trim()
    if (dest.isEmpty()) return null
    val endPos = skipOptionalImageLinkTitleAndClose(input, p)
    if (endPos < 0) return null
    return ParsedImageLinkToken(input.substring(startBracket + 1, labelEnd), dest, endPos)
}

private fun skipOptionalImageLinkTitleAndClose(input: String, startPos: Int): Int {
    var pos = startPos
    while (pos < input.length && (input[pos] == ' ' || input[pos] == '\t')) pos++
    if (pos < input.length && input[pos] == ')') return pos + 1
    if (pos < input.length && (input[pos] == '"' || input[pos] == '\'')) {
        val quote = input[pos]
        pos++
        while (pos < input.length) {
            if (input[pos] == '\\' && pos + 1 < input.length) {
                pos += 2
                continue
            }
            if (input[pos] == quote) {
                pos++
                break
            }
            pos++
        }
        while (pos < input.length && (input[pos] == ' ' || input[pos] == '\t')) pos++
        if (pos < input.length && input[pos] == ')') return pos + 1
    }
    return -1
}

private fun findClosingBackticksImageScan(input: String, fromIndex: Int, tickCount: Int): Int {
    var pos = fromIndex
    while (pos < input.length) {
        if (input[pos] == '`') {
            var count = 0
            while (pos + count < input.length && input[pos + count] == '`') count++
            if (count == tickCount) return pos
            pos += count
        } else {
            pos++
        }
    }
    return -1
}

private fun isBarePathBoundaryBefore(c: Char): Boolean = when (c) {
    ' ', '\t', '(', '[', '{', '<', '"', '\'', ':', ',', ';', '=' -> true
    else -> c.code >= 0x80
}

private fun isBareImageHardStopChar(c: Char): Boolean =
    c == '"' || c == '\'' || c == '`' || c == '<' || c == '>' ||
        c == '[' || c == ']' || c == '|' || c == ';' || c == '\r' || c == '\n'

private fun findMatchingBareParen(line: String, openPos: Int): Int {
    if (openPos >= line.length || line[openPos] != '(') return -1
    var depth = 1
    var j = openPos + 1
    while (j < line.length) {
        val c = line[j]
        if (isBareImageHardStopChar(c) || c in BARE_PATH_STOP_CJK_PUNCT) return -1
        if (c == '(') {
            depth++
        } else if (c == ')') {
            depth--
            if (depth == 0) return j
        }
        j++
    }
    return -1
}

private fun extractBareImageToken(line: String, start: Int): Pair<String, Int> {
    var p = start
    var parenDepth = 0
    while (p < line.length) {
        val c = line[p]
        if (isBareImageHardStopChar(c) || c in BARE_PATH_STOP_CJK_PUNCT) break
        if (c == ' ') {
            if (parenDepth > 0) {
                p++
                continue
            }
            if (p + 1 < line.length && line[p + 1] == '(' && !isInlineLinkImageExt(line.substring(start, p))) {
                val closeIdx = findMatchingBareParen(line, p + 1)
                if (closeIdx > p + 1 && closeIdx + 1 < line.length) {
                    val after = line[closeIdx + 1]
                    if (!isAsciiWhitespace(after) && !isBareImageHardStopChar(after) && after !in BARE_PATH_STOP_CJK_PUNCT) {
                        p++
                        continue
                    }
                }
            }
            break
        }
        if (isAsciiWhitespace(c)) break
        if (c == '(') {
            if (findMatchingBareParen(line, p) < 0) break
            parenDepth++
            p++
            continue
        }
        if (c == ')') {
            if (parenDepth == 0) break
            parenDepth--
            p++
            continue
        }
        p++
    }
    val token = line.substring(start, p).trimEnd('.', ',', ':', ';', '!', '?')
    return if (token.isEmpty()) "" to p else token to (start + token.length)
}

fun isPreviewableArtifactExtension(fileName: String): Boolean =
    isImageExtension(fileName) ||
        isSpreadsheetExtension(fileName) ||
        isDocumentPreviewExtension(fileName) ||
        isOfficeDeliverableExtension(fileName)

/**
 * Matches bare artifact filenames or relative paths mentioned in natural-language text
 * (e.g. `"选哪个插画作为新 logo？（对比见 illustration_options.md）"`) against [candidatePaths]
 * (ordered most-recent / highest-priority first), returning deduplicated candidate paths.
 */
fun matchMentionedPreviewArtifacts(
    text: String,
    candidatePaths: List<String>,
): List<String> {
    if (text.isBlank() || candidatePaths.isEmpty()) return emptyList()

    data class NormalizedCandidate(
        val original: String,
        val normalized: String,
        val baseName: String,
        val dedupKey: String,
    )

    val validCandidates = candidatePaths.mapNotNull { raw ->
        val norm = normalizeImageReferenceUrl(raw) ?: return@mapNotNull null
        if (hasParentTraversalSegment(norm) || isRestrictedAgentArtifactSubpath(norm)) return@mapNotNull null
        if (!isPreviewableArtifactExtension(norm)) return@mapNotNull null
        val base = pathBaseName(norm)
        NormalizedCandidate(
            original = norm,
            normalized = norm,
            baseName = base,
            dedupKey = imageRefDedupKey(norm),
        )
    }
    if (validCandidates.isEmpty()) return emptyList()

    val matched = ArrayList<String>()
    val seenKeys = HashSet<String>()

    fun record(cand: NormalizedCandidate) {
        if (seenKeys.add(cand.dedupKey)) {
            matched.add(cand.original)
        }
    }

    // 1. Match explicit filename/path tokens in text order (exact -> suffix -> basename)
    MENTIONED_ARTIFACT_TOKEN_REGEX.findAll(text).forEach { m ->
        val rawMention = m.groupValues[1].trim()
        val mentionNorm = rawMention.replace('\\', '/').trimStart('/').removePrefix("./")
        if (mentionNorm.isEmpty()) return@forEach
        val mentionBase = pathBaseName(mentionNorm)
        val found = validCandidates.firstOrNull { it.normalized.equals(mentionNorm, ignoreCase = true) }
            ?: validCandidates.firstOrNull { it.normalized.endsWith("/$mentionNorm", ignoreCase = true) }
            ?: validCandidates.firstOrNull { it.baseName.equals(mentionBase, ignoreCase = true) }
        if (found != null) {
            record(found)
        }
    }

    // 2. Also support filenames containing spaces or non-ASCII characters (e.g. CJK artifact names)
    for (cand in validCandidates) {
        if (cand.dedupKey in seenKeys) continue
        val base = cand.baseName
        if (base.length < 4) continue
        val idx = text.indexOf(base, ignoreCase = true)
        if (idx >= 0) {
            val beforeOk = idx == 0 || !isAsciiAlphaNumOrUnderscore(text[idx - 1])
            val afterIdx = idx + base.length
            val afterOk = afterIdx >= text.length || !isAsciiAlphaNumOrUnderscore(text[afterIdx])
            if (beforeOk && afterOk) {
                record(cand)
            }
        }
    }

    return matched
}

private fun isAsciiAlphaNumOrUnderscore(c: Char): Boolean =
    isAsciiAlpha(c) || isAsciiDigit(c) || c == '_'

/**
 * Collects recent previewable artifact paths (Markdown, images, spreadsheets, docs, PDFs)
 * from a session's timeline tool calls, activity items, work logs, recent messages, diff files,
 * and worktree files — ordered newest / highest-relevance first for [matchMentionedPreviewArtifacts].
 */
fun collectRecentPreviewArtifactPaths(
    timeline: SessionTimeline?,
    diffFiles: List<DiffFileStat> = emptyList(),
    worktreeFiles: List<String> = emptyList(),
    workspaceArtifactPaths: List<String> = emptyList(),
): List<String> {
    val result = ArrayList<String>()
    val seen = HashSet<String>()

    fun addCandidate(raw: String) {
        val norm = normalizeImageReferenceUrl(raw) ?: return
        if (hasParentTraversalSegment(norm) || isRestrictedAgentArtifactSubpath(norm)) return
        if (!isPreviewableArtifactExtension(norm)) return
        val key = imageRefDedupKey(norm)
        if (seen.add(key)) {
            result.add(norm)
        }
    }

    fun scanFreeText(raw: String) {
        if (raw.isBlank()) return
        EMBEDDED_PREVIEW_PATH_REGEX.findAll(raw).forEach { m ->
            addCandidate(m.value.trimEnd('.', ',', ':', ';', '!', '?'))
        }
        extractMarkdownImageRefs(raw).forEach { ref ->
            addCandidate(ref.normalizedPath)
        }
    }

    fun isPathKeyName(key: String): Boolean {
        val low = key.trim().lowercase()
        return low.contains("path") || low.contains("file") || low == "uri" || low == "url"
    }

    fun scanJsonElement(elem: JsonElement?, keyHint: String = "", depth: Int = 0) {
        if (elem == null || depth > 4) return
        when (elem) {
            is JsonPrimitive -> {
                if (elem.isString) {
                    val v = elem.content.trim()
                    if (isPathKeyName(keyHint) && v.length in 4..512 && v.indexOfAny(charArrayOf('\r', '\n')) < 0) {
                        addCandidate(v)
                    } else {
                        scanFreeText(v)
                    }
                }
            }
            is JsonObject -> {
                elem.forEach { (k, child) -> scanJsonElement(child, keyHint = k, depth = depth + 1) }
            }
            is JsonArray -> {
                elem.forEach { child -> scanJsonElement(child, keyHint = keyHint, depth = depth + 1) }
            }
        }
    }

    if (timeline != null) {
        timeline.toolCalls.asReversed().forEach { tc ->
            tc.locations.asReversed().forEach { addCandidate(it.path) }
            scanJsonElement(tc.input)
            scanFreeText(tc.output)
        }
        timeline.activitySummary?.items?.asReversed()?.forEach { item ->
            item.locations.asReversed().forEach { addCandidate(it.path) }
            item.filePaths.asReversed().forEach(::addCandidate)
            scanFreeText(item.inputText)
            scanFreeText(item.output)
            item.collab?.handoff?.let(::scanFreeText)
        }
        timeline.workLog.asReversed().forEach { wl ->
            wl.filePaths.asReversed().forEach(::addCandidate)
        }
        timeline.messages.takeLast(8).asReversed().forEach { msg ->
            scanFreeText(msg.content)
            msg.attachments.forEach { att -> addCandidate(att.path) }
        }
    }

    workspaceArtifactPaths.forEach(::addCandidate)
    diffFiles.forEach { addCandidate(it.path) }
    worktreeFiles.forEach(::addCandidate)

    return result
}
