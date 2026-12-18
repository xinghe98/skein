package io.github.xinghe98.skein.protocol

/**
 * Single-source metadata descriptor for a structured AI harness on Mobile KMP.
 * Mirrors Go `pkg/protocol/harness_registry.go` (`HarnessDescriptor`).
 */
data class HarnessDescriptor(
    val kind: String,
    val displayName: String,
    val shortLabel: String,
    val quotaDisplayName: String,
    val brand: String,
    val aliases: List<String> = emptyList(),
    val order: Int,
    val quotaOrder: Int,
    val foldUnsupportedQuotas: Boolean = false,
)

/**
 * Single-source Kotlin registry for built-in and wire-reported harnesses.
 *
 * Built-in harnesses provide fallback labels, brands, aliases, and sort order when connected
 * to older daemons or before a host connects, while any additional harness reported by `skeind`
 * via [HostState.harnesses] or [HostState.harnessUpgrades] is automatically merged and surfaced
 * across Settings, Model Picker, Handoff, Sidebar Grouping, and Usage/Quotas without editing
 * hardcoded UI switch tables.
 */
object HarnessRegistry {
    const val DEFAULT_DYNAMIC_ORDER: Int = 500

    val builtins: List<HarnessDescriptor> = listOf(
        HarnessDescriptor(
            kind = ProtocolConstants.HARNESS_CODEX,
            displayName = "Codex",
            shortLabel = "Codex",
            quotaDisplayName = "Codex",
            brand = "codex",
            aliases = emptyList(),
            order = 10,
            quotaOrder = 10,
            foldUnsupportedQuotas = false,
        ),
        HarnessDescriptor(
            kind = ProtocolConstants.HARNESS_OMP,
            displayName = "Oh-My-Pi",
            shortLabel = "OMP",
            quotaDisplayName = "OMP",
            brand = "omp",
            aliases = emptyList(),
            order = 20,
            quotaOrder = 30,
            foldUnsupportedQuotas = false,
        ),
        HarnessDescriptor(
            kind = ProtocolConstants.HARNESS_OPENCODE,
            displayName = "OpenCode",
            shortLabel = "OpenCode",
            quotaDisplayName = "OpenCode",
            brand = "opencode",
            aliases = emptyList(),
            order = 30,
            quotaOrder = 50,
            foldUnsupportedQuotas = true,
        ),
        HarnessDescriptor(
            kind = ProtocolConstants.HARNESS_AGY,
            displayName = "Antigravity",
            shortLabel = "Antigravity",
            quotaDisplayName = "Antigravity",
            brand = "antigravity",
            aliases = listOf("antigravity"),
            order = 40,
            quotaOrder = 20,
            foldUnsupportedQuotas = false,
        ),
        HarnessDescriptor(
            kind = ProtocolConstants.HARNESS_DROID,
            displayName = "Droid",
            shortLabel = "Droid",
            quotaDisplayName = "Factory Droid",
            brand = "droid",
            aliases = listOf("factory"),
            order = 50,
            quotaOrder = 40,
            foldUnsupportedQuotas = true,
        ),
    )

    val builtinStructuredKinds: List<String> = builtins.map { it.kind }

    private val descriptorsByKind: Map<String, HarnessDescriptor> =
        builtins.associateBy { it.kind }

    private val aliasToKind: Map<String, String> = buildMap {
        builtins.forEach { desc ->
            desc.aliases.forEach { alias ->
                val normAlias = alias.trim().lowercase()
                if (normAlias.isNotEmpty()) {
                    put(normAlias, desc.kind)
                }
            }
        }
    }

    /**
     * Trims, lowercases, and resolves built-in harness aliases
     * (e.g. `"antigravity" -> "agy"`, `"factory" -> "droid"`).
     */
    fun normalizeKind(raw: String): String {
        val trimmed = raw.trim().lowercase()
        if (trimmed.isEmpty()) return ""
        return aliasToKind[trimmed] ?: trimmed
    }

    /**
     * Reports whether [raw] identifies a structured AI harness (non-empty and not `"pty"`).
     */
    fun isStructuredKind(raw: String): Boolean {
        val norm = normalizeKind(raw)
        return norm.isNotEmpty() && norm != ProtocolConstants.HARNESS_PTY
    }

    fun descriptor(kind: String): HarnessDescriptor? {
        val norm = normalizeKind(kind)
        if (norm.isEmpty()) return null
        return descriptorsByKind[norm]
    }

    fun displayName(kind: String, info: HarnessInfo? = null): String {
        val fromInfo = info?.displayName?.trim().orEmpty()
        if (fromInfo.isNotEmpty()) return fromInfo
        val norm = normalizeKind(kind)
        if (norm.isEmpty()) return ""
        descriptorsByKind[norm]?.displayName?.let { return it }
        return capitalizeKind(norm)
    }

    fun shortLabel(kind: String, info: HarnessInfo? = null): String {
        val fromShort = info?.shortLabel?.trim().orEmpty()
        if (fromShort.isNotEmpty()) return fromShort
        val fromDisplay = info?.displayName?.trim().orEmpty()
        if (fromDisplay.isNotEmpty()) return fromDisplay
        val norm = normalizeKind(kind)
        if (norm.isEmpty()) return ""
        descriptorsByKind[norm]?.shortLabel?.let { return it }
        return kind.trim().ifEmpty { norm }
    }

    fun quotaDisplayName(kind: String, info: HarnessInfo? = null): String {
        val fromInfo = info?.displayName?.trim().orEmpty()
        if (fromInfo.isNotEmpty()) return fromInfo
        val norm = normalizeKind(kind)
        if (norm.isEmpty()) return ""
        descriptorsByKind[norm]?.quotaDisplayName?.let { return it }
        return displayName(kind, info)
    }

    fun brandId(kind: String, info: HarnessInfo? = null): String {
        val fromInfo = info?.brand?.trim()?.lowercase().orEmpty()
        if (fromInfo.isNotEmpty()) return fromInfo
        val norm = normalizeKind(kind)
        if (norm.isEmpty()) return ""
        return descriptorsByKind[norm]?.brand.orEmpty()
    }

    fun order(kind: String, info: HarnessInfo? = null): Int {
        val fromInfo = info?.order ?: 0
        if (fromInfo != 0) return fromInfo
        val norm = normalizeKind(kind)
        return descriptorsByKind[norm]?.order ?: DEFAULT_DYNAMIC_ORDER
    }

    fun quotaOrder(kind: String, info: HarnessInfo? = null): Int {
        val norm = normalizeKind(kind)
        descriptorsByKind[norm]?.quotaOrder?.let { return it }
        val fromInfo = info?.order ?: 0
        if (fromInfo != 0) return fromInfo
        return DEFAULT_DYNAMIC_ORDER
    }

    /**
     * Mirrors Go `pkg/protocol.HarnessFoldsUnsupportedQuotas`: reports whether a 0-window
     * `unsupported` quota entry for [kind] folds into the compact footnote in unfiltered views.
     */
    fun foldsUnsupportedQuotas(kind: String): Boolean {
        val norm = normalizeKind(kind)
        return descriptorsByKind[norm]?.foldUnsupportedQuotas ?: true
    }

    /**
     * Merges all structured (non-PTY) harnesses from [harnesses] and [upgradeStates] with
     * built-in fallback descriptors (as unavailable placeholders when absent), sorted
     * deterministically by `(order, kind)`.
     */
    fun effectiveStructuredHarnesses(
        harnesses: List<HarnessInfo>,
        upgradeStates: List<HarnessUpgradeState> = emptyList(),
    ): List<HarnessInfo> {
        val byKind = LinkedHashMap<String, HarnessInfo>()

        for (raw in harnesses) {
            val norm = normalizeKind(raw.kind)
            if (!isStructuredKind(norm)) continue
            val normalized = if (raw.kind == norm) raw else raw.copy(kind = norm)
            val existing = byKind[norm]
            byKind[norm] = if (existing == null) normalized else mergeHarnessInfo(existing, normalized)
        }

        for (upgrade in upgradeStates) {
            val norm = normalizeKind(upgrade.kind)
            if (!isStructuredKind(norm)) continue
            if (norm !in byKind) {
                val desc = descriptorsByKind[norm]
                byKind[norm] = HarnessInfo(
                    kind = norm,
                    displayName = desc?.displayName ?: capitalizeKind(norm),
                    shortLabel = desc?.shortLabel ?: norm,
                    brand = desc?.brand.orEmpty(),
                    order = desc?.order ?: DEFAULT_DYNAMIC_ORDER,
                    available = false,
                    version = upgrade.currentVersion,
                    supportsUpgrade = upgrade.supportsUpgrade,
                    supportsUpgradeCheck = upgrade.supportsCheck,
                )
            }
        }

        for (desc in builtins) {
            if (desc.kind !in byKind) {
                byKind[desc.kind] = HarnessInfo(
                    kind = desc.kind,
                    displayName = desc.displayName,
                    shortLabel = desc.shortLabel,
                    brand = desc.brand,
                    order = desc.order,
                    available = false,
                )
            }
        }

        return byKind.values.sortedWith(
            compareBy<HarnessInfo> { order(it.kind, it) }.thenBy { it.kind },
        )
    }

    /**
     * Merges all structured (non-PTY) harnesses from [hostState] (`harnesses` and `harnessUpgrades`)
     * with built-in fallback descriptors, sorted deterministically by `(order, kind)`.
     */
    fun effectiveStructuredHarnesses(hostState: HostState?): List<HarnessInfo> {
        if (hostState == null) {
            return effectiveStructuredHarnesses(emptyList(), emptyList())
        }
        return effectiveStructuredHarnesses(hostState.harnesses, hostState.harnessUpgrades)
    }

    /**
     * Returns the deduplicated union of structured harnesses across all [hosts], merged with
     * built-in fallback descriptors and sorted deterministically by `(order, kind)`.
     */
    fun effectiveStructuredHarnessesAcrossHosts(hosts: List<HostState>): List<HarnessInfo> {
        if (hosts.isEmpty()) {
            return effectiveStructuredHarnesses(emptyList(), emptyList())
        }
        val allHarnesses = ArrayList<HarnessInfo>()
        val allUpgrades = ArrayList<HarnessUpgradeState>()
        for (host in hosts) {
            allHarnesses.addAll(host.harnesses)
            allUpgrades.addAll(host.harnessUpgrades)
        }
        return effectiveStructuredHarnesses(allHarnesses, allUpgrades)
    }

    private fun mergeHarnessInfo(existing: HarnessInfo, incoming: HarnessInfo): HarnessInfo {
        val primary = when {
            incoming.available && !existing.available -> incoming
            existing.available && !incoming.available -> existing
            incoming.models.size > existing.models.size -> incoming
            else -> existing
        }
        val secondary = if (primary === existing) incoming else existing
        return primary.copy(
            displayName = primary.displayName.ifBlank { secondary.displayName },
            shortLabel = primary.shortLabel.ifBlank { secondary.shortLabel },
            brand = primary.brand.ifBlank { secondary.brand },
            order = if (primary.order != 0) primary.order else secondary.order,
            available = primary.available || secondary.available,
            version = primary.version.ifBlank { secondary.version },
            binaryPath = primary.binaryPath.ifBlank { secondary.binaryPath },
            models = primary.models.ifEmpty { secondary.models },
            catalogStatus = primary.catalogStatus.ifBlank { secondary.catalogStatus },
            catalogError = primary.catalogError.ifBlank { secondary.catalogError },
            modelsFetchedAt = primary.modelsFetchedAt.ifBlank { secondary.modelsFetchedAt },
            supportsQuotas = primary.supportsQuotas || secondary.supportsQuotas,
            supportsUpgrade = primary.supportsUpgrade || secondary.supportsUpgrade,
            supportsUpgradeCheck = primary.supportsUpgradeCheck || secondary.supportsUpgradeCheck,
        )
    }

    private fun capitalizeKind(kind: String): String {
        val trimmed = kind.trim()
        if (trimmed.isEmpty()) return ""
        return trimmed.replaceFirstChar { ch ->
            if (ch.isLowerCase()) ch.titlecase() else ch.toString()
        }
    }
}
