package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.graphics.vector.PathNode
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import io.github.xinghe98.skein.protocol.HarnessInfo
import io.github.xinghe98.skein.protocol.HarnessRegistry
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import io.github.xinghe98.skein.ui.theme.SkeinTypographyTokens
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.min
import kotlin.math.sin

enum class SkeinBrandId {
    CODEX,
    OMP,
    OPENCODE,
    ANTIGRAVITY,
    DROID,
    OPENAI,
    ANTHROPIC,
    GOOGLE,
    XAI,
    DEEPSEEK,
    ZHIPU,
    QWEN,
    MOONSHOT,
    META,
    MISTRAL,
    MINIMAX,
    OPENROUTER,
    GENERIC,
}

/**
 * Resolves a wire brand identifier (e.g. `"anthropic"`, `"codex"`, `"antigravity"`) to a known
 * vector [SkeinBrandId], or `null` if no custom vector logo exists for it.
 */
fun resolveBrandById(brandId: String): SkeinBrandId? =
    when (brandId.trim().lowercase()) {
        "codex" -> SkeinBrandId.CODEX
        "omp", "oh-my-pi", "ohmypi" -> SkeinBrandId.OMP
        "opencode" -> SkeinBrandId.OPENCODE
        "antigravity", "agy" -> SkeinBrandId.ANTIGRAVITY
        "droid", "factory" -> SkeinBrandId.DROID
        "openai" -> SkeinBrandId.OPENAI
        "anthropic", "claude" -> SkeinBrandId.ANTHROPIC
        "google", "gemini" -> SkeinBrandId.GOOGLE
        "xai", "x-ai" -> SkeinBrandId.XAI
        "deepseek" -> SkeinBrandId.DEEPSEEK
        "zhipu", "glm", "zai" -> SkeinBrandId.ZHIPU
        "qwen" -> SkeinBrandId.QWEN
        "moonshot", "kimi" -> SkeinBrandId.MOONSHOT
        "meta" -> SkeinBrandId.META
        "mistral" -> SkeinBrandId.MISTRAL
        "minimax" -> SkeinBrandId.MINIMAX
        "openrouter" -> SkeinBrandId.OPENROUTER
        else -> null
    }

internal fun resolveHarnessBrandOrNull(
    harness: String,
    info: HarnessInfo? = null,
): SkeinBrandId? {
    val regBrand = HarnessRegistry.brandId(harness, info)
    if (regBrand.isNotEmpty()) {
        resolveBrandById(regBrand)?.let { return it }
    }
    val norm = HarnessRegistry.normalizeKind(harness)
    if (norm.isNotEmpty()) {
        resolveBrandById(norm)?.let { return it }
    }
    return null
}

fun resolveHarnessBrand(
    harness: String,
    info: HarnessInfo? = null,
): SkeinBrandId = resolveHarnessBrandOrNull(harness, info) ?: SkeinBrandId.OPENROUTER

/**
 * Infers the upstream model-provider brand matching `pkg/protocol/brand.go` (`ResolveModelBrand`):
 *  1a. Basename after last '/' in [modelId]
 *  1b. [displayName]
 *  1c. Earlier path segments in [modelId] (closest to basename first)
 *  2.  Declared [provider] string
 *  3.  Hosting [harness] brand via [resolveHarnessBrandOrNull], falling back to [SkeinBrandId.OPENROUTER].
 */
fun resolveModelBrand(
    modelId: String,
    displayName: String = "",
    provider: String = "",
    harness: String = "",
): SkeinBrandId {
    val id = modelId.trim()
    val name = displayName.trim()

    val segs = if (id.isNotEmpty()) {
        id.split('/').map { it.trim() }.filter { it.isNotEmpty() }
    } else {
        emptyList()
    }

    // 1a. Basename after last '/'.
    if (segs.isNotEmpty()) {
        matchModelBrandText(segs.last())?.let { return it }
    }

    // 1b. Display name.
    if (name.isNotEmpty()) {
        matchModelBrandText(name)?.let { return it }
    }

    // 1c. Middle and prefix path segments (closest to basename first).
    for (i in segs.size - 2 downTo 0) {
        matchModelBrandText(segs[i])?.let { return it }
        matchSpecificProviderSegment(segs[i])?.let { return it }
    }

    // 2. Declared provider string.
    matchProviderBrand(provider)?.let { return it }

    // 3. Fallback to harness brand, else OpenRouter.
    return resolveHarnessBrandOrNull(harness) ?: SkeinBrandId.OPENROUTER
}

private fun matchModelBrandText(raw: String): SkeinBrandId? {
    val s = raw.trim().lowercase()
    if (s.isEmpty()) return null
    return when {
        s.contains("grok") -> SkeinBrandId.XAI
        s.contains("deepseek") -> SkeinBrandId.DEEPSEEK
        s.contains("glm") ||
            s.contains("chatglm") ||
            s.contains("codegeex") ||
            s.contains("zhipu") ||
            s.contains("z-ai") -> SkeinBrandId.ZHIPU
        s.contains("claude") -> SkeinBrandId.ANTHROPIC
        s.contains("gpt") ||
            s.contains("chatgpt") ||
            s.contains("codex") ||
            hasBoundedToken(s, "o1") ||
            hasBoundedToken(s, "o3") ||
            hasBoundedToken(s, "o4") -> SkeinBrandId.OPENAI
        s.contains("gemini") ||
            s.contains("gemma") ||
            hasTokenPrefix(s, "palm") ||
            s.contains("antigravity") -> SkeinBrandId.GOOGLE
        s.contains("qwen") ||
            hasTokenPrefix(s, "qwq") ||
            hasTokenPrefix(s, "qvq") -> SkeinBrandId.QWEN
        s.contains("kimi") ||
            s.contains("moonshot") -> SkeinBrandId.MOONSHOT
        s.contains("llama") -> SkeinBrandId.META
        s.contains("mistral") ||
            s.contains("mixtral") ||
            s.contains("codestral") ||
            s.contains("devstral") ||
            s.contains("pixtral") ||
            s.contains("ministral") -> SkeinBrandId.MISTRAL
        s.contains("minimax") ||
            hasTokenPrefix(s, "abab") -> SkeinBrandId.MINIMAX
        else -> null
    }
}

private fun matchSpecificProviderSegment(raw: String): SkeinBrandId? {
    val s = raw.trim().lowercase()
    if (s.isEmpty()) return null
    return when {
        s.contains("openai") -> SkeinBrandId.OPENAI
        s.contains("anthropic") -> SkeinBrandId.ANTHROPIC
        s.contains("google") || s.contains("vertex") -> SkeinBrandId.GOOGLE
        hasBoundedToken(s, "xai") || s.contains("x-ai") || s.contains("x.ai") -> SkeinBrandId.XAI
        s.contains("deepseek") -> SkeinBrandId.DEEPSEEK
        s.contains("zhipu") || hasBoundedToken(s, "zai") || s.contains("z-ai") -> SkeinBrandId.ZHIPU
        s.contains("alibaba") || s.contains("dashscope") -> SkeinBrandId.QWEN
        s.contains("moonshot") -> SkeinBrandId.MOONSHOT
        hasBoundedToken(s, "meta") -> SkeinBrandId.META
        s.contains("mistral") -> SkeinBrandId.MISTRAL
        s.contains("minimax") -> SkeinBrandId.MINIMAX
        else -> null
    }
}

private fun matchProviderBrand(raw: String): SkeinBrandId? {
    val p = raw.trim().lowercase()
    if (p.isEmpty()) return null
    return when {
        p.contains("openai") -> SkeinBrandId.OPENAI
        p.contains("anthropic") || p.contains("claude") -> SkeinBrandId.ANTHROPIC
        p.contains("google") || p.contains("gemini") || p.contains("vertex") -> SkeinBrandId.GOOGLE
        hasBoundedToken(p, "xai") || p.contains("x-ai") || p.contains("x.ai") || p.contains("grok") -> SkeinBrandId.XAI
        p.contains("deepseek") -> SkeinBrandId.DEEPSEEK
        p.contains("zhipu") || p.contains("glm") || hasBoundedToken(p, "zai") || p.contains("z-ai") -> SkeinBrandId.ZHIPU
        p.contains("qwen") || p.contains("alibaba") || p.contains("dashscope") -> SkeinBrandId.QWEN
        p.contains("moonshot") || p.contains("kimi") -> SkeinBrandId.MOONSHOT
        hasBoundedToken(p, "meta") -> SkeinBrandId.META
        p.contains("mistral") -> SkeinBrandId.MISTRAL
        p.contains("minimax") -> SkeinBrandId.MINIMAX
        p.contains("opencode") -> SkeinBrandId.OPENCODE
        hasBoundedToken(p, "omp") -> SkeinBrandId.OMP
        p.contains("antigravity") -> SkeinBrandId.ANTIGRAVITY
        p.contains("droid") || p.contains("factory") -> SkeinBrandId.DROID
        p.contains("openrouter") || p.contains("routing") -> SkeinBrandId.OPENROUTER
        else -> null
    }
}

private fun isAsciiAlnum(ch: Char): Boolean =
    (ch in 'a'..'z') || (ch in '0'..'9')

private fun hasBoundedToken(s: String, tok: String): Boolean {
    if (tok.isEmpty() || s.length < tok.length) return false
    var i = 0
    while (i <= s.length - tok.length) {
        val start = s.indexOf(tok, startIndex = i)
        if (start < 0) return false
        val end = start + tok.length
        val beforeOk = start == 0 || !isAsciiAlnum(s[start - 1])
        val afterOk = end == s.length || !isAsciiAlnum(s[end])
        if (beforeOk && afterOk) return true
        i = start + 1
    }
    return false
}

private fun hasTokenPrefix(s: String, tok: String): Boolean {
    if (tok.isEmpty() || s.length < tok.length) return false
    var i = 0
    while (i <= s.length - tok.length) {
        val start = s.indexOf(tok, startIndex = i)
        if (start < 0) return false
        if (start == 0 || !isAsciiAlnum(s[start - 1])) return true
        i = start + 1
    }
    return false
}

// Official vector path data for the 5 harnesses (+ OpenAI).
internal const val OPENAI_BLOSSOM_PATH_DATA: String =
    "M9.205 8.658v-2.26c0-.19.072-.333.238-.428l4.543-2.616c.619-.357 1.356-.523 2.117-.523 2.854 0 4.662 2.212 4.662 4.566 0 .167 0 .357-.024.547l-4.71-2.759a.797.797 0 00-.856 0l-5.97 3.473z" +
        "m10.609 8.8V12.06c0-.333-.143-.57-.429-.737l-5.97-3.473 1.95-1.118a.433.433 0 01.476 0l4.543 2.617c1.309.76 2.189 2.378 2.189 3.948 0 1.808-1.07 3.473-2.76 4.163z" +
        "M7.802 12.703l-1.95-1.142c-.167-.095-.239-.238-.239-.428V5.899c0-2.545 1.95-4.472 4.591-4.472 1 0 1.927.333 2.712.928L8.23 5.067c-.285.166-.428.404-.428.737v6.898z" +
        "M12 15.128l-2.795-1.57v-3.33L12 8.658l2.795 1.57v3.33L12 15.128z" +
        "m1.796 7.23c-1 0-1.927-.332-2.712-.927l4.686-2.712c.285-.166.428-.404.428-.737v-6.898l1.974 1.142c.167.095.238.238.238.428v5.233c0 2.545-1.974 4.472-4.614 4.472z" +
        "m-5.637-5.303l-4.544-2.617c-1.308-.761-2.188-2.378-2.188-3.948A4.482 4.482 0 014.21 6.327v5.423c0 .333.143.571.428.738l5.947 3.449-1.95 1.118a.432.432 0 01-.476 0z" +
        "m-.262 3.9c-2.688 0-4.662-2.021-4.662-4.519 0-.19.024-.38.047-.57l4.686 2.71c.286.167.571.167.856 0l5.97-3.448v2.26c0 .19-.07.333-.237.428l-4.543 2.616c-.619.357-1.356.523-2.117.523z" +
        "m5.899 2.83a5.947 5.947 0 005.827-4.756C22.287 18.339 24 15.84 24 13.296c0-1.665-.713-3.282-1.998-4.448.119-.5.19-.999.19-1.498 0-3.401-2.759-5.947-5.946-5.947-.642 0-1.26.095-1.88.31A5.962 5.962 0 0010.205 0a5.947 5.947 0 00-5.827 4.757C1.713 5.447 0 7.945 0 10.49c0 1.666.713 3.283 1.998 4.448-.119.5-.19 1-.19 1.499 0 3.401 2.759 5.946 5.946 5.946.642 0 1.26-.095 1.88-.309a5.96 5.96 0 004.162 1.713z"

internal const val OMP_PI_PATH_DATA: String =
    "M10 14h44v9H43v33h-9V23h-9v22h-9V23H10z"

internal const val OPENCODE_FRAME_PATH_DATA: String =
    "M128 96H384V416H128ZM192 160V352H320V160Z"

internal const val ANTIGRAVITY_ARCH_PATH_DATA: String =
    "M21.751 22.607c1.34 1.005 3.35.335 1.508-1.508C17.73 15.74 18.904 1 12.037 1 " +
        "5.17 1 6.342 15.74.815 21.1c-2.01 2.009.167 2.511 1.507 1.506 " +
        "5.192-3.517 4.857-9.714 9.715-9.714 4.857 0 4.522 6.197 9.714 9.715z"

internal const val DROID_FRAME_PATH_DATA: String =
    "M7.5 2.5H16.5L21.5 7.5V16.5L16.5 21.5H7.5L2.5 16.5V7.5ZM9.2 6.5L6.5 9.2V14.8L9.2 17.5H14.8L17.5 14.8V9.2L14.8 6.5Z"

internal const val DROID_CORE_PATH_DATA: String =
    "M9.5 10H14.5V14H9.5Z"

/**
 * Expands SVG 1.1/2 compressed arc flags (e.g. `a.797.797 0 00-.856 0` or `A4.482 4.482 0 014.21 6.327`)
 * into whitespace-separated tokens because Compose's [PathParser] reads all 7 arc parameters as
 * delimited floats and silently drops arcs whose 1-bit flags touch adjacent digits.
 */
internal fun normalizeSvgArcFlags(pathData: String): String {
    val n = pathData.length
    val out = StringBuilder(n + 32)
    var i = 0

    fun skipSeparators() {
        while (i < n && (pathData[i] == ' ' || pathData[i] == '\t' || pathData[i] == '\n' || pathData[i] == '\r' || pathData[i] == ',')) {
            i++
        }
    }

    fun readNumber(): String? {
        skipSeparators()
        if (i >= n) return null
        val start = i
        if (pathData[i] == '+' || pathData[i] == '-') i++
        var hasDigits = false
        while (i < n && pathData[i] in '0'..'9') {
            hasDigits = true
            i++
        }
        if (i < n && pathData[i] == '.') {
            i++
            while (i < n && pathData[i] in '0'..'9') {
                hasDigits = true
                i++
            }
        }
        if (!hasDigits) {
            i = start
            return null
        }
        if (i < n && (pathData[i] == 'e' || pathData[i] == 'E')) {
            val expStart = i
            i++
            if (i < n && (pathData[i] == '+' || pathData[i] == '-')) i++
            var hasExpDigits = false
            while (i < n && pathData[i] in '0'..'9') {
                hasExpDigits = true
                i++
            }
            if (!hasExpDigits) i = expStart
        }
        return pathData.substring(start, i)
    }

    fun readFlag(): Char? {
        skipSeparators()
        if (i < n && (pathData[i] == '0' || pathData[i] == '1')) {
            return pathData[i++]
        }
        return null
    }

    while (i < n) {
        val ch = pathData[i]
        if (ch == 'a' || ch == 'A') {
            out.append(ch)
            i++
            while (i < n) {
                skipSeparators()
                if (i >= n) break
                val next = pathData[i]
                if (next !in '0'..'9' && next != '.' && next != '+' && next != '-') break
                val rx = readNumber() ?: break
                val ry = readNumber() ?: break
                val rot = readNumber() ?: break
                val largeArc = readFlag() ?: break
                val sweep = readFlag() ?: break
                val x = readNumber() ?: break
                val y = readNumber() ?: break
                out.append(' ').append(rx)
                    .append(' ').append(ry)
                    .append(' ').append(rot)
                    .append(' ').append(largeArc)
                    .append(' ').append(sweep)
                    .append(' ').append(x)
                    .append(' ').append(y)
            }
        } else {
            out.append(ch)
            i++
        }
    }
    return out.toString()
}

internal fun parseBrandPathNodes(pathData: String): List<PathNode> =
    PathParser().parsePathString(normalizeSvgArcFlags(pathData)).toNodes()

private fun buildBrandPath(
    pathData: String,
    fillType: PathFillType = PathFillType.NonZero,
): Path = PathParser().parsePathString(normalizeSvgArcFlags(pathData)).toPath().apply {
    this.fillType = fillType
}

private val openAiBlossomPath: Path by lazy {
    buildBrandPath(OPENAI_BLOSSOM_PATH_DATA, PathFillType.EvenOdd)
}

private val ompPiPath: Path by lazy {
    buildBrandPath(OMP_PI_PATH_DATA)
}

private val openCodeFramePath: Path by lazy {
    buildBrandPath(OPENCODE_FRAME_PATH_DATA, PathFillType.EvenOdd)
}

private val antigravityArchPath: Path by lazy {
    buildBrandPath(ANTIGRAVITY_ARCH_PATH_DATA)
}

private val droidFramePath: Path by lazy {
    buildBrandPath(DROID_FRAME_PATH_DATA, PathFillType.EvenOdd)
}

private val droidCorePath: Path by lazy {
    buildBrandPath(DROID_CORE_PATH_DATA, PathFillType.NonZero)
}

// Official brand palette constants (exempt via DesignLintTest allowedColorTokenFiles + inline allow).
private val BrandOmpPink = Color(0xFFF84FCC) // design-lint:allow
private val BrandOmpViolet = Color(0xFF9362F4) // design-lint:allow
private val BrandOmpCyan = Color(0xFF00DBE4) // design-lint:allow
private val BrandAntigravityBlue = Color(0xFF3186FF) // design-lint:allow
private val BrandAntigravityGreen = Color(0xFF00B95C) // design-lint:allow
private val BrandAntigravityRed = Color(0xFFFC413D) // design-lint:allow
private val BrandAntigravityYellow = Color(0xFFFFE432) // design-lint:allow
private val BrandAntigravityGold = Color(0xFFFBBC04) // design-lint:allow
private val BrandDroidLightOrange = Color(0xFFFF8A4C) // design-lint:allow
private val BrandDroidOrange = Color(0xFFEF6F2E) // design-lint:allow
private val BrandDroidDeepOrange = Color(0xFFD9531E) // design-lint:allow
private val BrandOpenAiGreen = Color(0xFF10A37F) // design-lint:allow
private val BrandAnthropicClay = Color(0xFFD97757) // design-lint:allow
private val BrandGoogleBlue = Color(0xFF4285F4) // design-lint:allow
private val BrandGoogleRed = Color(0xFFEA4335) // design-lint:allow
private val BrandGoogleYellow = Color(0xFFFBBC05) // design-lint:allow
private val BrandGoogleGreen = Color(0xFF34A853) // design-lint:allow
private val BrandXaiDark = Color(0xFFE4E4E7) // design-lint:allow
private val BrandXaiLight = Color(0xFF18181B) // design-lint:allow
private val BrandDeepSeekBlue = Color(0xFF4D6BFE) // design-lint:allow
private val BrandZhipuBlue = Color(0xFF3B5BFF) // design-lint:allow
private val BrandQwenViolet = Color(0xFF6D5DF6) // design-lint:allow
private val BrandMoonshotDark = Color(0xFF60A5FA) // design-lint:allow
private val BrandMoonshotLight = Color(0xFF2563EB) // design-lint:allow
private val BrandMetaBlue = Color(0xFF0081FB) // design-lint:allow
private val BrandMistralOrange = Color(0xFFFA520F) // design-lint:allow
private val BrandMistralAmber = Color(0xFFFFAF00) // design-lint:allow
private val BrandMiniMaxCrimson = Color(0xFFE11D48) // design-lint:allow
private val BrandMiniMaxCoral = Color(0xFFF97316) // design-lint:allow
private val BrandOpenRouterIndigo = Color(0xFF6467F2) // design-lint:allow

/**
 * Renders a crisp, multi-colored vector brand logo for a harness or model vendor via Compose Canvas.
 */
@Composable
fun BrandLogo(
    brand: SkeinBrandId,
    size: Dp = 16.dp,
    contentDescription: String? = null,
    alpha: Float = 1f,
    modifier: Modifier = Modifier,
) {
    val isDark = SkeinTheme.colors.isDark
    val inheritedColor = LocalContentColor.current
    val monochromeTint = if (inheritedColor != Color.Unspecified) inheritedColor else SkeinTheme.colors.text
    val effectiveAlpha = alpha.coerceIn(0f, 1f)
    val semanticsMod = if (contentDescription != null) {
        modifier.semantics { this.contentDescription = contentDescription }
    } else {
        modifier
    }

    val ompBrush = if (brand == SkeinBrandId.OMP) {
        remember {
            Brush.linearGradient(
                0f to BrandOmpPink,
                0.5f to BrandOmpViolet,
                1f to BrandOmpCyan,
                start = Offset(10f, 14f),
                end = Offset(54f, 56f),
            )
        }
    } else {
        null
    }
    val antigravityGradients = if (brand == SkeinBrandId.ANTIGRAVITY) {
        remember {
            listOf(
                Brush.radialGradient(
                    0f to BrandAntigravityGreen,
                    0.56f to BrandAntigravityGreen.copy(alpha = 0.82f),
                    1f to BrandAntigravityGreen.copy(alpha = 0f),
                    center = Offset(4.8f, 8.2f),
                    radius = 10.4f,
                ),
                Brush.radialGradient(
                    0f to BrandAntigravityRed,
                    0.50f to BrandAntigravityRed.copy(alpha = 0.84f),
                    1f to BrandAntigravityRed.copy(alpha = 0f),
                    center = Offset(17.6f, 5.0f),
                    radius = 8.6f,
                ),
                Brush.radialGradient(
                    0f to BrandAntigravityYellow,
                    0.46f to BrandAntigravityGold.copy(alpha = 0.92f),
                    1f to BrandAntigravityGold.copy(alpha = 0f),
                    center = Offset(11.2f, 1.8f),
                    radius = 7.8f,
                ),
                Brush.radialGradient(
                    0f to BrandAntigravityBlue,
                    0.58f to BrandAntigravityBlue.copy(alpha = 0.90f),
                    1f to BrandAntigravityBlue.copy(alpha = 0f),
                    center = Offset(12.0f, 17.8f),
                    radius = 12.2f,
                ),
            )
        }
    } else {
        null
    }
    val droidBrush = if (brand == SkeinBrandId.DROID) {
        remember {
            Brush.linearGradient(
                0f to BrandDroidLightOrange,
                0.5f to BrandDroidOrange,
                1f to BrandDroidDeepOrange,
                start = Offset(2.5f, 2.5f),
                end = Offset(21.5f, 21.5f),
            )
        }
    } else {
        null
    }

    Canvas(modifier = semanticsMod.size(size)) {
        val w = this.size.width
        val h = this.size.height
        val d = min(w, h)
        if (d <= 2f) return@Canvas
        val ox = (w - d) * 0.5f
        val oy = (h - d) * 0.5f
        val cx = w * 0.5f
        val cy = h * 0.5f
        val stroke = (d * 0.115f).coerceAtLeast(1.2f)

        when (brand) {
            SkeinBrandId.CODEX -> {
                val scale = d / 24f
                withTransform({
                    translate(left = ox, top = oy)
                    scale(scaleX = scale, scaleY = scale, pivot = Offset.Zero)
                }) {
                    drawPath(
                        path = openAiBlossomPath,
                        color = monochromeTint.copy(alpha = effectiveAlpha),
                    )
                }
            }

            SkeinBrandId.OMP -> {
                val scale = d / 64f
                withTransform({
                    translate(left = ox, top = oy)
                    scale(scaleX = scale, scaleY = scale, pivot = Offset.Zero)
                }) {
                    drawPath(
                        path = ompPiPath,
                        brush = requireNotNull(ompBrush),
                        alpha = effectiveAlpha,
                    )
                }
            }

            SkeinBrandId.OPENCODE -> {
                val scale = d / 512f
                withTransform({
                    translate(left = ox, top = oy)
                    scale(scaleX = scale, scaleY = scale, pivot = Offset.Zero)
                }) {
                    drawRect(
                        color = monochromeTint.copy(alpha = effectiveAlpha * 0.28f),
                        topLeft = Offset(192f, 224f),
                        size = Size(128f, 128f),
                    )
                    drawPath(
                        path = openCodeFramePath,
                        color = monochromeTint.copy(alpha = effectiveAlpha),
                    )
                }
            }

            SkeinBrandId.ANTIGRAVITY -> {
                val scale = d / 24f
                withTransform({
                    translate(left = ox, top = oy)
                    scale(scaleX = scale, scaleY = scale, pivot = Offset.Zero)
                }) {
                    clipPath(antigravityArchPath) {
                        val boundsTopLeft = Offset(-2f, -2f)
                        val boundsSize = Size(28f, 28f)
                        drawRect(
                            color = BrandAntigravityBlue.copy(alpha = effectiveAlpha),
                            topLeft = boundsTopLeft,
                            size = boundsSize,
                        )
                        antigravityGradients?.forEach { brush ->
                            drawRect(
                                brush = brush,
                                topLeft = boundsTopLeft,
                                size = boundsSize,
                                alpha = effectiveAlpha,
                            )
                        }
                    }
                }
            }

            SkeinBrandId.DROID -> {
                val scale = d / 24f
                withTransform({
                    translate(left = ox, top = oy)
                    scale(scaleX = scale, scaleY = scale, pivot = Offset.Zero)
                }) {
                    val brush = requireNotNull(droidBrush)
                    drawPath(
                        path = droidFramePath,
                        brush = brush,
                        alpha = effectiveAlpha,
                    )
                    drawPath(
                        path = droidCorePath,
                        brush = brush,
                        alpha = effectiveAlpha,
                    )
                }
            }

            SkeinBrandId.OPENAI -> {
                val scale = d / 24f
                withTransform({
                    translate(left = ox, top = oy)
                    scale(scaleX = scale, scaleY = scale, pivot = Offset.Zero)
                }) {
                    drawPath(
                        path = openAiBlossomPath,
                        color = BrandOpenAiGreen.copy(alpha = effectiveAlpha),
                    )
                }
            }

            SkeinBrandId.ANTHROPIC -> {
                val col = BrandAnthropicClay.copy(alpha = effectiveAlpha)
                val rOuter = d * 0.43f
                val rInner = d * 0.10f
                for (i in 0 until 8) {
                    val a = (i * 45.0 - 90.0) * PI / 180.0
                    val len = if (i % 2 == 0) rOuter else rOuter * 0.78f
                    drawLine(
                        color = col,
                        start = Offset(cx + rInner * cos(a).toFloat(), cy + rInner * sin(a).toFloat()),
                        end = Offset(cx + len * cos(a).toFloat(), cy + len * sin(a).toFloat()),
                        strokeWidth = stroke * 1.1f,
                        cap = StrokeCap.Round,
                    )
                }
            }

            SkeinBrandId.GOOGLE -> {
                val radius = d * 0.36f
                val topLeft = Offset(cx - radius, cy - radius)
                val arcSize = Size(radius * 2f, radius * 2f)
                val arcStroke = Stroke(width = stroke * 1.25f, cap = StrokeCap.Butt)
                drawArc(BrandGoogleRed.copy(alpha = effectiveAlpha), -135f, 95f, false, topLeft, arcSize, style = arcStroke)
                drawArc(BrandGoogleYellow.copy(alpha = effectiveAlpha), 140f, 85f, false, topLeft, arcSize, style = arcStroke)
                drawArc(BrandGoogleGreen.copy(alpha = effectiveAlpha), 45f, 95f, false, topLeft, arcSize, style = arcStroke)
                drawArc(BrandGoogleBlue.copy(alpha = effectiveAlpha), -10f, 55f, false, topLeft, arcSize, style = arcStroke)
                drawLine(
                    color = BrandGoogleBlue.copy(alpha = effectiveAlpha),
                    start = Offset(cx + d * 0.02f, cy),
                    end = Offset(cx + radius + stroke * 0.35f, cy),
                    strokeWidth = stroke * 1.15f,
                    cap = StrokeCap.Round,
                )
            }

            SkeinBrandId.XAI -> {
                val col = (if (isDark) BrandXaiDark else BrandXaiLight).copy(alpha = effectiveAlpha)
                drawLine(
                    color = col,
                    start = Offset(w * 0.22f, h * 0.80f),
                    end = Offset(w * 0.78f, h * 0.20f),
                    strokeWidth = stroke * 1.3f,
                    cap = StrokeCap.Round,
                )
                drawLine(
                    color = col,
                    start = Offset(w * 0.24f, h * 0.22f),
                    end = Offset(w * 0.46f, h * 0.46f),
                    strokeWidth = stroke * 1.2f,
                    cap = StrokeCap.Round,
                )
                drawLine(
                    color = col,
                    start = Offset(w * 0.56f, h * 0.56f),
                    end = Offset(w * 0.78f, h * 0.80f),
                    strokeWidth = stroke * 1.2f,
                    cap = StrokeCap.Round,
                )
            }

            SkeinBrandId.DEEPSEEK -> {
                val col = BrandDeepSeekBlue.copy(alpha = effectiveAlpha)
                val body = Path().apply {
                    moveTo(w * 0.16f, h * 0.54f)
                    cubicTo(w * 0.22f, h * 0.24f, w * 0.62f, h * 0.22f, w * 0.74f, h * 0.48f)
                    lineTo(w * 0.88f, h * 0.34f)
                    lineTo(w * 0.84f, h * 0.58f)
                    cubicTo(w * 0.68f, h * 0.82f, w * 0.24f, h * 0.80f, w * 0.16f, h * 0.54f)
                    close()
                }
                drawPath(body, color = col)
                drawCircle(
                    color = (if (isDark) BrandXaiDark else Color.White).copy(alpha = effectiveAlpha * 0.9f), // design-lint:allow
                    radius = d * 0.065f,
                    center = Offset(w * 0.36f, h * 0.48f),
                )
            }

            SkeinBrandId.ZHIPU -> {
                val col = BrandZhipuBlue.copy(alpha = effectiveAlpha)
                val zPath = Path().apply {
                    moveTo(w * 0.20f, h * 0.24f)
                    lineTo(w * 0.80f, h * 0.24f)
                    lineTo(w * 0.20f, h * 0.76f)
                    lineTo(w * 0.80f, h * 0.76f)
                }
                drawPath(zPath, color = col, style = Stroke(width = stroke * 1.3f, cap = StrokeCap.Round, join = StrokeJoin.Round))
            }

            SkeinBrandId.QWEN -> {
                val col = BrandQwenViolet.copy(alpha = effectiveAlpha)
                val outer = d * 0.42f
                val inner = d * 0.20f
                val path = Path().apply {
                    for (i in 0 until 12) {
                        val r = if (i % 2 == 0) outer else inner
                        val a = (-90.0 + i * 30.0) * PI / 180.0
                        val px = cx + r * cos(a).toFloat()
                        val py = cy + r * sin(a).toFloat()
                        if (i == 0) moveTo(px, py) else lineTo(px, py)
                    }
                    close()
                }
                drawPath(path, color = col, style = Stroke(width = stroke * 0.95f, join = StrokeJoin.Round))
                drawCircle(color = col, radius = d * 0.10f, center = Offset(cx, cy))
            }

            SkeinBrandId.MOONSHOT -> {
                val col = (if (isDark) BrandMoonshotDark else BrandMoonshotLight).copy(alpha = effectiveAlpha)
                val r = d * 0.37f
                drawArc(
                    color = col,
                    startAngle = 35f,
                    sweepAngle = 250f,
                    useCenter = false,
                    topLeft = Offset(cx - r, cy - r),
                    size = Size(r * 2f, r * 2f),
                    style = Stroke(width = stroke * 1.35f, cap = StrokeCap.Round),
                )
                drawCircle(
                    color = col,
                    radius = d * 0.085f,
                    center = Offset(cx + d * 0.22f, cy - d * 0.20f),
                )
            }

            SkeinBrandId.META -> {
                val col = BrandMetaBlue.copy(alpha = effectiveAlpha)
                val inf = Path().apply {
                    moveTo(cx, cy)
                    cubicTo(w * 0.36f, h * 0.20f, w * 0.12f, h * 0.24f, w * 0.14f, cy)
                    cubicTo(w * 0.12f, h * 0.76f, w * 0.36f, h * 0.80f, cx, cy)
                    cubicTo(w * 0.64f, h * 0.20f, w * 0.88f, h * 0.24f, w * 0.86f, cy)
                    cubicTo(w * 0.88f, h * 0.76f, w * 0.64f, h * 0.80f, cx, cy)
                }
                drawPath(inf, color = col, style = Stroke(width = stroke * 1.15f, cap = StrokeCap.Round, join = StrokeJoin.Round))
            }

            SkeinBrandId.MISTRAL -> {
                val orange = BrandMistralOrange.copy(alpha = effectiveAlpha)
                val amber = BrandMistralAmber.copy(alpha = effectiveAlpha)
                val cell = d * 0.15f
                val startX = cx - cell * 2.5f
                val startY = cy - cell * 2.0f
                val blocks = listOf(
                    Triple(0, 0, amber), Triple(4, 0, amber),
                    Triple(0, 1, orange), Triple(1, 1, amber), Triple(3, 1, amber), Triple(4, 1, orange),
                    Triple(0, 2, orange), Triple(2, 2, orange), Triple(4, 2, orange),
                    Triple(0, 3, orange), Triple(4, 3, orange),
                )
                for ((gx, gy, c) in blocks) {
                    drawRect(
                        color = c,
                        topLeft = Offset(startX + gx * cell, startY + gy * cell),
                        size = Size(cell * 0.96f, cell * 0.96f),
                    )
                }
            }

            SkeinBrandId.MINIMAX -> {
                val crimson = BrandMiniMaxCrimson.copy(alpha = effectiveAlpha)
                val coral = BrandMiniMaxCoral.copy(alpha = effectiveAlpha)
                val wave = Path().apply {
                    moveTo(w * 0.14f, h * 0.74f)
                    lineTo(w * 0.26f, h * 0.26f)
                    lineTo(cx, h * 0.62f)
                    lineTo(w * 0.74f, h * 0.26f)
                    lineTo(w * 0.86f, h * 0.74f)
                }
                drawPath(wave, color = crimson, style = Stroke(width = stroke * 1.25f, cap = StrokeCap.Round, join = StrokeJoin.Round))
                drawCircle(color = coral, radius = d * 0.08f, center = Offset(cx, h * 0.26f))
            }

            SkeinBrandId.OPENROUTER -> {
                val col = BrandOpenRouterIndigo.copy(alpha = effectiveAlpha)
                val branchTop = Path().apply {
                    moveTo(w * 0.18f, cy)
                    cubicTo(w * 0.44f, cy, w * 0.46f, h * 0.28f, w * 0.78f, h * 0.28f)
                }
                val branchBot = Path().apply {
                    moveTo(w * 0.18f, cy)
                    cubicTo(w * 0.44f, cy, w * 0.46f, h * 0.72f, w * 0.78f, h * 0.72f)
                }
                drawPath(branchTop, color = col, style = Stroke(width = stroke, cap = StrokeCap.Round))
                drawPath(branchBot, color = col, style = Stroke(width = stroke, cap = StrokeCap.Round))
                val nodeR = d * 0.105f
                drawCircle(color = col, radius = nodeR, center = Offset(w * 0.18f, cy))
                drawCircle(color = col, radius = nodeR, center = Offset(w * 0.78f, h * 0.28f))
                drawCircle(color = col, radius = nodeR, center = Offset(w * 0.78f, h * 0.72f))
            }

            SkeinBrandId.GENERIC -> {
                val col = monochromeTint.copy(alpha = effectiveAlpha)
                val diamond = Path().apply {
                    moveTo(cx, oy + d * 0.14f)
                    lineTo(ox + d * 0.86f, cy)
                    lineTo(cx, oy + d * 0.86f)
                    lineTo(ox + d * 0.14f, cy)
                    close()
                }
                drawPath(
                    path = diamond,
                    color = col,
                    style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round),
                )
                drawCircle(
                    color = col.copy(alpha = effectiveAlpha * 0.75f),
                    radius = d * 0.11f,
                    center = Offset(cx, cy),
                )
            }
        }
    }
}

/**
 * Renders the vector brand logo for a harness kind / wire [HarnessInfo], falling back to a clean
 * token-styled monogram badge when a dynamically plugged-in harness has no custom vector logo.
 */
@Composable
fun BrandLogo(
    harnessKind: String,
    harnessInfo: HarnessInfo? = null,
    size: Dp = 16.dp,
    contentDescription: String? = null,
    alpha: Float = 1f,
    modifier: Modifier = Modifier,
) {
    val resolvedBrand = resolveHarnessBrandOrNull(harnessKind, harnessInfo)
    if (resolvedBrand != null) {
        BrandLogo(
            brand = resolvedBrand,
            size = size,
            contentDescription = contentDescription,
            alpha = alpha,
            modifier = modifier,
        )
        return
    }

    val colors = SkeinTheme.colors
    val tokens = SkeinTheme.tokens
    val effectiveAlpha = alpha.coerceIn(0f, 1f)
    val label = HarnessRegistry.shortLabel(harnessKind, harnessInfo).ifBlank { harnessKind.trim() }
    val monogram = remember(label) { harnessFallbackMonogram(label) }
    val semanticsMod = if (contentDescription != null) {
        modifier.semantics { this.contentDescription = contentDescription }
    } else {
        modifier
    }
    val cornerRadius = (size.value * 0.28f).coerceAtLeast(3f).dp
    val fontSize = (size.value * if (monogram.length > 1) 0.44f else 0.54f).coerceIn(7f, 14f).sp

    Box(
        modifier = semanticsMod
            .size(size)
            .alpha(effectiveAlpha)
            .clip(RoundedCornerShape(cornerRadius))
            .background(SkeinTheme.chipBg)
            .border(BorderStroke(0.5.dp, tokens.hairlineBorder), RoundedCornerShape(cornerRadius)),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = monogram,
            color = colors.text,
            style = SkeinTypographyTokens.monoSmall.copy(
                fontSize = fontSize,
                lineHeight = fontSize,
                fontWeight = FontWeight.SemiBold,
            ),
            maxLines = 1,
            softWrap = false,
        )
    }
}

internal fun harnessFallbackMonogram(rawLabel: String): String {
    val trimmed = rawLabel.trim()
    if (trimmed.isEmpty()) return "?"
    val words = trimmed.split(Regex("[\\s/_-]+")).filter { it.isNotBlank() }
    return if (words.size >= 2) {
        "${words[0].first()}${words[1].first()}".uppercase()
    } else {
        trimmed.take(2).uppercase()
    }
}
