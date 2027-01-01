package io.github.xinghe98.skein.protocol

/**
 * Pure multiplatform Git repository URL detector and normalizer mirroring Go `pkg/protocol/git_url.go`.
 *
 * Supported remote forms:
 * - https://host/owner/repo[.git]
 * - http://host[:port]/owner/repo[.git]
 * - ssh://[user@]host[:port]/owner/repo[.git]
 * - git://host[:port]/owner/repo[.git]
 * - SCP-like SSH: user@host:owner/repo[.git] (e.g. git@github.com:org/repo.git)
 *
 * Local POSIX/Windows paths (including C:\repo, C:/repo, D:repo, \\server\share, ~/repo, ./repo),
 * file://, ext::, fd::, and inputs with whitespace, control chars, backslashes, or leading '-' are rejected.
 */
object GitUrlSupport {
    private val supportedSchemes = setOf("https", "http", "ssh", "git")

    fun isGitCloneUrl(raw: String): Boolean = parseGitCloneUrl(raw) != null

    fun extractGitRepoName(raw: String): String =
        parseGitCloneUrl(raw)?.repoName ?: "repo"

    fun sanitizeDisplayUrl(raw: String): String {
        val parsed = parseGitCloneUrl(raw) ?: return raw.trim()
        return parsed.displayUrl
    }

    data class ParsedGitUrl(
        val cloneUrl: String,
        val displayUrl: String,
        val repoName: String,
        val scheme: String,
    )

    fun parseGitCloneUrl(raw: String): ParsedGitUrl? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty() || trimmed.startsWith("-")) return null
        for (ch in trimmed) {
            if (ch.code < 0x20 || ch.code == 0x7f || ch.isWhitespace() || ch == '\\') {
                return null
            }
        }
        val schemeIdx = trimmed.indexOf("://")
        return if (schemeIdx > 0) {
            parseSchemeUrl(trimmed, trimmed.substring(0, schemeIdx).lowercase(), schemeIdx)
        } else {
            parseScpUrl(trimmed)
        }
    }

    private fun parseSchemeUrl(trimmed: String, scheme: String, schemeIdx: Int): ParsedGitUrl? {
        if (scheme !in supportedSchemes) return null
        val afterScheme = trimmed.substring(schemeIdx + 3)
        val slashIdx = afterScheme.indexOf('/')
        if (slashIdx <= 0) return null

        val authority = afterScheme.substring(0, slashIdx)
        val pathAndRest = afterScheme.substring(slashIdx)
        val fragmentStripped = if (scheme == "https" || scheme == "http") {
            pathAndRest.substringBefore('#')
        } else {
            pathAndRest
        }
        val queryPart = if ('?' in fragmentStripped) "?" + fragmentStripped.substringAfter('?') else ""
        val rawPath = fragmentStripped.substringBefore('?')

        val atIdx = authority.lastIndexOf('@')
        val userInfo = if (atIdx >= 0) authority.substring(0, atIdx) else ""
        val hostPort = if (atIdx >= 0) authority.substring(atIdx + 1) else authority
        if (hostPort.isEmpty()) return null

        val hostname = extractHostname(hostPort) ?: return null
        if (!isValidHost(hostname)) return null

        val cleanPath = rawPath.trim('/')
        if (cleanPath.isEmpty() || cleanPath == "." || cleanPath == "..") return null
        val segments = cleanPath.split('/')
        if (segments.any { it == ".." }) return null

        val normPath = stripTrailingGitSuffix(cleanPath)
        if (normPath.isEmpty()) return null

        val normalizedCloneUrl = "$scheme://$authority/$cleanPath$queryPart"
        val displayAuthority = when {
            userInfo.isEmpty() -> hostPort
            scheme == "ssh" -> {
                val userOnly = userInfo.substringBefore(':')
                if (userOnly.isNotEmpty()) "$userOnly@$hostPort" else hostPort
            }
            else -> hostPort
        }
        val displayUrl = "$scheme://$displayAuthority/$cleanPath$queryPart"

        return ParsedGitUrl(
            cloneUrl = normalizedCloneUrl,
            displayUrl = displayUrl,
            repoName = extractRepoNameFromPath(normPath),
            scheme = scheme,
        )
    }

    private fun parseScpUrl(trimmed: String): ParsedGitUrl? {
        val atIdx = trimmed.indexOf('@')
        if (atIdx <= 0) return null
        val user = trimmed.substring(0, atIdx)
        val rest = trimmed.substring(atIdx + 1)
        val colonIdx = rest.indexOf(':')
        if (colonIdx <= 0 || colonIdx >= rest.length - 1) return null

        val host = rest.substring(0, colonIdx)
        val repoPath = rest.substring(colonIdx + 1)
        if (!isValidScpUser(user) || !isValidHost(host.lowercase())) return null
        if (repoPath.startsWith("//")) return null

        val cleanPath = repoPath.trim('/')
        if (cleanPath.isEmpty() || cleanPath == "." || cleanPath == "..") return null
        if (cleanPath.split('/').any { it == ".." }) return null

        val normPath = stripTrailingGitSuffix(cleanPath)
        if (normPath.isEmpty()) return null

        val normalizedClonePath = repoPath.trimEnd('/')
        if (normalizedClonePath.isEmpty()) return null
        val cloneUrl = "$user@$host:$normalizedClonePath"

        return ParsedGitUrl(
            cloneUrl = cloneUrl,
            displayUrl = cloneUrl,
            repoName = extractRepoNameFromPath(normPath),
            scheme = "scp",
        )
    }

    private fun extractHostname(hostPort: String): String? {
        if (hostPort.startsWith("[")) {
            val endBracket = hostPort.indexOf(']')
            if (endBracket <= 1) return null
            val portSuffix = hostPort.substring(endBracket + 1)
            if (portSuffix.isNotEmpty()) {
                if (!portSuffix.startsWith(":") || portSuffix.length == 1) return null
                if (!portSuffix.substring(1).all { it.isDigit() }) return null
            }
            return hostPort.substring(1, endBracket).lowercase()
        }
        val colonIdx = hostPort.indexOf(':')
        return if (colonIdx >= 0) {
            val port = hostPort.substring(colonIdx + 1)
            if (port.isEmpty() || !port.all { it.isDigit() }) return null
            hostPort.substring(0, colonIdx).lowercase()
        } else {
            hostPort.lowercase()
        }
    }

    private fun isValidScpUser(user: String): Boolean {
        if (user.isEmpty() || user.startsWith("-")) return false
        return user.all { ch ->
            (ch in 'a'..'z') || (ch in 'A'..'Z') || (ch in '0'..'9') || ch == '.' || ch == '_' || ch == '-'
        }
    }

    private fun isValidHost(host: String): Boolean {
        if (host.isEmpty() || host.startsWith("-") || host.startsWith(".") || host.endsWith(".")) {
            return false
        }
        if (':' in host) {
            return host.all { ch ->
                (ch in '0'..'9') || (ch in 'a'..'f') || (ch in 'A'..'F') || ch == ':'
            }
        }
        return host.all { ch ->
            (ch in 'a'..'z') || (ch in 'A'..'Z') || (ch in '0'..'9') || ch == '.' || ch == '-' || ch == '_'
        }
    }

    private fun stripTrailingGitSuffix(path: String): String {
        val trimmed = path.trim('/')
        if (trimmed.equals(".git", ignoreCase = true)) return ""
        return if (trimmed.length > 4 && trimmed.endsWith(".git", ignoreCase = true)) {
            trimmed.dropLast(4).trimEnd('/')
        } else {
            trimmed
        }
    }

    private fun extractRepoNameFromPath(normPath: String): String {
        val leaf = normPath.trim('/').split('/').lastOrNull { it.isNotBlank() }.orEmpty()
        val stripped = stripTrailingGitSuffix(leaf)
        val sanitized = buildString(stripped.length) {
            for (ch in stripped) {
                if (ch.code < 0x20 || ch.code == 0x7f || ch in "/\\:*?\"<>|") {
                    append('-')
                } else {
                    append(ch)
                }
            }
        }.trim('.', ' ', '-')
        return if (sanitized.isEmpty() || sanitized == "." || sanitized == "..") "repo" else sanitized
    }
}
