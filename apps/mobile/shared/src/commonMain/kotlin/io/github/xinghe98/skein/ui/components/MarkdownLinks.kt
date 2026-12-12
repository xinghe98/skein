package io.github.xinghe98.skein.ui.components

import io.github.xinghe98.skein.protocol.DiffFileStat

data class MarkdownLinkContext(
    val worktreeRootPath: String = "",
    val projectRootPath: String = "",
    val diffFiles: List<DiffFileStat> = emptyList(),
    val worktreeFiles: List<String> = emptyList(),
) {
    companion object {
        val Empty = MarkdownLinkContext()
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
    if (dest.isEmpty() || dest.startsWith("#")) return null

    if (dest.startsWith("http://", ignoreCase = true) ||
        dest.startsWith("https://", ignoreCase = true) ||
        dest.startsWith("mailto:", ignoreCase = true)
    ) {
        return MarkdownLinkTarget.WebUrl(dest)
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
    if (trimmed.startsWith("@") || trimmed.startsWith("-")) return null
    if (trimmed.startsWith("http://", ignoreCase = true) ||
        trimmed.startsWith("https://", ignoreCase = true) ||
        trimmed.startsWith("mailto:", ignoreCase = true) ||
        trimmed.startsWith("skein://", ignoreCase = true) ||
        trimmed.startsWith("file://", ignoreCase = true)
    ) {
        return null
    }
    // Reject single-segment slash commands like /plan or /compact
    if (trimmed.startsWith("/") && trimmed.indexOf('/', startIndex = 1) < 0) return null
    if (trimmed.any { it in INLINE_CODE_FORBIDDEN_CHARS }) return null
    if (isUnsupportedUriScheme(trimmed)) return null

    val parsed = parseFileLinkInternal(rawUrl = trimmed, isFileUri = false, context = context) ?: return null
    val pathOnly = parsed.decodedPath
    if (pathOnly.isBlank() || pathOnly == "." || pathOnly == ".." || pathOnly.endsWith("/")) return null

    if (parsed.matchedDiffFile != null || parsed.matchedWorktreePath != null) {
        return parsed
    }

    val hasPathSeparator = trimmed.contains('/') || trimmed.contains('\\')
    val hasExplicitLine = parsed.lineStart != null
    if (!hasPathSeparator && !hasExplicitLine) return null

    if (!hasRecognizedFileExtension(parsed.fileName)) return null
    return parsed
}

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
    val beforeHash = if (hashIdx >= 0) rawUrl.substring(0, hashIdx) else rawUrl
    val fragment = if (hashIdx >= 0) rawUrl.substring(hashIdx + 1).trim() else ""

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

    val strippedRelative = stripWorkspaceRoot(
        normalizedPath = normalizedPath,
        worktreeRootPath = context.worktreeRootPath,
        projectRootPath = context.projectRootPath,
    )
    val initialRelative = when {
        strippedRelative.isNotEmpty() -> strippedRelative
        !isAbsolutePath(normalizedPath) -> normalizedPath.removePrefix("./")
        else -> ""
    }

    val fileName = normalizedPath.substringAfterLast('/').ifBlank { normalizedPath }

    val matchedDiff = matchDiffFile(
        relativePath = initialRelative,
        decodedPath = normalizedPath,
        fileName = fileName,
        diffFiles = context.diffFiles,
    )
    val matchedWorktree = matchWorktreePath(
        relativePath = initialRelative,
        decodedPath = normalizedPath,
        fileName = fileName,
        worktreeFiles = context.worktreeFiles,
    )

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
    var p = raw.trim().replace('\\', '/')
    // Strip leading '/' before Windows drive letters: /C:/Users/... -> C:/Users/...
    if (p.length >= 3 && p[0] == '/' && p[1].isLetter() && p[2] == ':') {
        p = p.substring(1)
    }
    // Collapse duplicate internal slashes while preserving a single leading '/'
    val leadingSlash = p.startsWith("/")
    val body = if (leadingSlash) p.substring(1) else p
    val collapsed = MULTI_SLASH_REGEX.replace(body, "/")
    p = if (leadingSlash) "/$collapsed" else collapsed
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

private fun stripWorkspaceRoot(
    normalizedPath: String,
    worktreeRootPath: String,
    projectRootPath: String,
): String {
    val candidates = listOf(worktreeRootPath, projectRootPath)
        .map(::normalizeFilePath)
        .filter { it.isNotBlank() }
    for (root in candidates) {
        val cleanRoot = root.trimEnd('/')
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

private fun matchDiffFile(
    relativePath: String,
    decodedPath: String,
    fileName: String,
    diffFiles: List<DiffFileStat>,
): DiffFileStat? {
    if (diffFiles.isEmpty()) return null
    val normalizedEntries = diffFiles.map { stat -> stat to normalizeFilePath(stat.path) }
        .filter { it.second.isNotBlank() }
    if (normalizedEntries.isEmpty()) return null

    val normRel = normalizeFilePath(relativePath)
    val normDecoded = normalizeFilePath(decodedPath)

    // 1. Exact normalized match
    if (normRel.isNotEmpty()) {
        normalizedEntries.firstOrNull { it.second == normRel }?.let { return it.first }
        normalizedEntries.firstOrNull { it.second.equals(normRel, ignoreCase = true) }?.let { return it.first }
    }
    normalizedEntries.firstOrNull { it.second == normDecoded }?.let { return it.first }
    normalizedEntries.firstOrNull { it.second.equals(normDecoded, ignoreCase = true) }?.let { return it.first }

    // 2. Suffix match
    if (normRel.isNotEmpty()) {
        val suffixMatches = normalizedEntries.filter { (_, entryPath) ->
            entryPath.endsWith("/$normRel", ignoreCase = true) ||
                normRel.endsWith("/$entryPath", ignoreCase = true)
        }
        if (suffixMatches.size == 1) return suffixMatches[0].first
    }
    val decodedSuffixMatches = normalizedEntries
        .filter { (_, entryPath) -> normDecoded.endsWith("/$entryPath", ignoreCase = true) }
        .sortedByDescending { it.second.length }
    if (decodedSuffixMatches.isNotEmpty()) {
        val topLen = decodedSuffixMatches[0].second.length
        if (decodedSuffixMatches.count { it.second.length == topLen } == 1) {
            return decodedSuffixMatches[0].first
        }
    }

    // 3. Unique basename match
    if (fileName.isNotEmpty()) {
        val exactBase = normalizedEntries.filter { (_, entryPath) ->
            entryPath.substringAfterLast('/') == fileName
        }
        if (exactBase.size == 1) return exactBase[0].first
        val ciBase = normalizedEntries.filter { (_, entryPath) ->
            entryPath.substringAfterLast('/').equals(fileName, ignoreCase = true)
        }
        if (ciBase.size == 1) return ciBase[0].first
    }
    return null
}

private fun matchWorktreePath(
    relativePath: String,
    decodedPath: String,
    fileName: String,
    worktreeFiles: List<String>,
): String? {
    if (worktreeFiles.isEmpty()) return null
    val normalizedEntries = worktreeFiles.map { raw -> raw to normalizeFilePath(raw) }
        .filter { it.second.isNotBlank() }
    if (normalizedEntries.isEmpty()) return null

    val normRel = normalizeFilePath(relativePath)
    val normDecoded = normalizeFilePath(decodedPath)

    // 1. Exact normalized match
    if (normRel.isNotEmpty()) {
        normalizedEntries.firstOrNull { it.second == normRel }?.let { return it.first }
        normalizedEntries.firstOrNull { it.second.equals(normRel, ignoreCase = true) }?.let { return it.first }
    }
    normalizedEntries.firstOrNull { it.second == normDecoded }?.let { return it.first }
    normalizedEntries.firstOrNull { it.second.equals(normDecoded, ignoreCase = true) }?.let { return it.first }

    // 2. Suffix match
    if (normRel.isNotEmpty()) {
        val suffixMatches = normalizedEntries.filter { (_, entryPath) ->
            entryPath.endsWith("/$normRel", ignoreCase = true) ||
                normRel.endsWith("/$entryPath", ignoreCase = true)
        }
        if (suffixMatches.size == 1) return suffixMatches[0].first
    }
    val decodedSuffixMatches = normalizedEntries
        .filter { (_, entryPath) -> normDecoded.endsWith("/$entryPath", ignoreCase = true) }
        .sortedByDescending { it.second.length }
    if (decodedSuffixMatches.isNotEmpty()) {
        val topLen = decodedSuffixMatches[0].second.length
        if (decodedSuffixMatches.count { it.second.length == topLen } == 1) {
            return decodedSuffixMatches[0].first
        }
    }

    // 3. Unique basename match
    if (fileName.isNotEmpty()) {
        val exactBase = normalizedEntries.filter { (_, entryPath) ->
            entryPath.substringAfterLast('/') == fileName
        }
        if (exactBase.size == 1) return exactBase[0].first
        val ciBase = normalizedEntries.filter { (_, entryPath) ->
            entryPath.substringAfterLast('/').equals(fileName, ignoreCase = true)
        }
        if (ciBase.size == 1) return ciBase[0].first
    }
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
private val DOCUMENT_PREVIEW_EXTENSIONS = setOf("docx", "doc", "odt", "rtf", "md", "markdown", "txt")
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
