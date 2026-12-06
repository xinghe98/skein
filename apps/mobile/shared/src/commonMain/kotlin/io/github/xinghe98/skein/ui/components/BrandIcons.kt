package io.github.xinghe98.skein.ui.components

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import io.github.xinghe98.skein.protocol.ProtocolConstants
import io.github.xinghe98.skein.ui.theme.SkeinTheme
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.min
import kotlin.math.sin

enum class SkeinBrandId {
    CODEX,
    OMP,
    OPENCODE,
    ANTIGRAVITY,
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
}

private fun resolveHarnessBrandOrNull(harness: String): SkeinBrandId? =
    when (harness.trim().lowercase()) {
        ProtocolConstants.HARNESS_CODEX -> SkeinBrandId.CODEX
        ProtocolConstants.HARNESS_OMP, "oh-my-pi", "ohmypi" -> SkeinBrandId.OMP
        ProtocolConstants.HARNESS_OPENCODE -> SkeinBrandId.OPENCODE
        ProtocolConstants.HARNESS_AGY, "antigravity" -> SkeinBrandId.ANTIGRAVITY
        else -> null
    }

fun resolveHarnessBrand(harness: String): SkeinBrandId =
    resolveHarnessBrandOrNull(harness) ?: SkeinBrandId.OPENROUTER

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

// Official brand palette constants (exempt via DesignLintTest allowedColorTokenFiles + inline allow).
private val BrandCodexGreen = Color(0xFF10A37F) // design-lint:allow
private val BrandOmpRose = Color(0xFFE85D75) // design-lint:allow
private val BrandOpenCodeDark = Color(0xFF38BDF8) // design-lint:allow
private val BrandOpenCodeLight = Color(0xFF0284C7) // design-lint:allow
private val BrandAntigravityViolet = Color(0xFF7C5CFF) // design-lint:allow
private val BrandAntigravityCyan = Color(0xFF38BDF8) // design-lint:allow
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
    val effectiveAlpha = alpha.coerceIn(0f, 1f)
    val semanticsMod = if (contentDescription != null) {
        modifier.semantics { this.contentDescription = contentDescription }
    } else {
        modifier
    }

    Canvas(modifier = semanticsMod.size(size)) {
        val w = this.size.width
        val h = this.size.height
        val d = min(w, h)
        if (d <= 2f) return@Canvas
        val cx = w * 0.5f
        val cy = h * 0.5f
        val stroke = (d * 0.115f).coerceAtLeast(1.2f)

        when (brand) {
            SkeinBrandId.CODEX -> {
                val col = BrandCodexGreen.copy(alpha = effectiveAlpha)
                val hex = Path().apply {
                    val r = d * 0.43f
                    for (i in 0 until 6) {
                        val a = (-90.0 + i * 60.0) * PI / 180.0
                        val px = cx + r * cos(a).toFloat()
                        val py = cy + r * sin(a).toFloat()
                        if (i == 0) moveTo(px, py) else lineTo(px, py)
                    }
                    close()
                }
                drawPath(hex, color = col, style = Stroke(width = stroke, join = StrokeJoin.Round))
                val chev = Path().apply {
                    moveTo(cx - d * 0.14f, cy - d * 0.14f)
                    lineTo(cx + d * 0.04f, cy)
                    lineTo(cx - d * 0.14f, cy + d * 0.14f)
                }
                drawPath(chev, color = col, style = Stroke(width = stroke, cap = StrokeCap.Round, join = StrokeJoin.Round))
                drawLine(
                    color = col,
                    start = Offset(cx + d * 0.06f, cy + d * 0.14f),
                    end = Offset(cx + d * 0.19f, cy + d * 0.14f),
                    strokeWidth = stroke,
                    cap = StrokeCap.Round,
                )
            }

            SkeinBrandId.OMP -> {
                val col = BrandOmpRose.copy(alpha = effectiveAlpha)
                val topBar = Path().apply {
                    moveTo(w * 0.16f, h * 0.34f)
                    quadraticTo(w * 0.28f, h * 0.22f, w * 0.84f, h * 0.26f)
                }
                drawPath(topBar, color = col, style = Stroke(width = stroke * 1.15f, cap = StrokeCap.Round))
                val leftLeg = Path().apply {
                    moveTo(w * 0.37f, h * 0.28f)
                    quadraticTo(w * 0.35f, h * 0.62f, w * 0.26f, h * 0.82f)
                }
                drawPath(leftLeg, color = col, style = Stroke(width = stroke * 1.15f, cap = StrokeCap.Round))
                val rightLeg = Path().apply {
                    moveTo(w * 0.65f, h * 0.28f)
                    lineTo(w * 0.65f, h * 0.70f)
                    quadraticTo(w * 0.65f, h * 0.82f, w * 0.78f, h * 0.78f)
                }
                drawPath(rightLeg, color = col, style = Stroke(width = stroke * 1.15f, cap = StrokeCap.Round))
            }

            SkeinBrandId.OPENCODE -> {
                val col = (if (isDark) BrandOpenCodeDark else BrandOpenCodeLight).copy(alpha = effectiveAlpha)
                val pad = d * 0.12f
                val boxSize = d - 2f * pad
                drawRoundRect(
                    color = col,
                    topLeft = Offset(cx - boxSize / 2f, cy - boxSize / 2f),
                    size = Size(boxSize, boxSize),
                    cornerRadius = CornerRadius(d * 0.18f, d * 0.18f),
                    style = Stroke(width = stroke),
                )
                val innerSize = d * 0.34f
                drawRoundRect(
                    color = col.copy(alpha = effectiveAlpha * 0.88f),
                    topLeft = Offset(cx - innerSize / 2f, cy - innerSize / 2f),
                    size = Size(innerSize, innerSize),
                    cornerRadius = CornerRadius(d * 0.08f, d * 0.08f),
                )
            }

            SkeinBrandId.ANTIGRAVITY -> {
                val primary = BrandAntigravityViolet.copy(alpha = effectiveAlpha)
                val accent = BrandAntigravityCyan.copy(alpha = effectiveAlpha)
                val star = Path().apply {
                    val outer = d * 0.44f
                    val inner = d * 0.14f
                    moveTo(cx, cy - outer)
                    quadraticTo(cx + inner * 0.35f, cy - inner * 0.35f, cx + outer, cy)
                    quadraticTo(cx + inner * 0.35f, cy + inner * 0.35f, cx, cy + outer)
                    quadraticTo(cx - inner * 0.35f, cy + inner * 0.35f, cx - outer, cy)
                    quadraticTo(cx - inner * 0.35f, cy - inner * 0.35f, cx, cy - outer)
                    close()
                }
                drawPath(star, color = primary)
                drawCircle(
                    color = accent,
                    radius = d * 0.11f,
                    center = Offset(cx, cy),
                )
            }

            SkeinBrandId.OPENAI -> {
                val col = BrandOpenAiGreen.copy(alpha = effectiveAlpha)
                val orbit = d * 0.21f
                val petalR = d * 0.19f
                for (i in 0 until 6) {
                    val a = (i * 60.0 - 90.0) * PI / 180.0
                    val px = cx + orbit * cos(a).toFloat()
                    val py = cy + orbit * sin(a).toFloat()
                    drawCircle(
                        color = col,
                        radius = petalR,
                        center = Offset(px, py),
                        style = Stroke(width = stroke * 0.9f),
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
        }
    }
}
