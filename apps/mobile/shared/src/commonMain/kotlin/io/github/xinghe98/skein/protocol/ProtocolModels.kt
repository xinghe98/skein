package io.github.xinghe98.skein.protocol

import kotlinx.serialization.EncodeDefault
import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.nullable
import kotlinx.serialization.builtins.serializer
import kotlinx.serialization.descriptors.SerialDescriptor
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

val ProtocolJson: Json = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true
    encodeDefaults = true
    explicitNulls = false
}

object ProtocolConstants {
    const val SCHEMA_VERSION = "v1"
    const val JSON_RPC_VERSION = "2.0"

    // Transport modes (pkg/protocol/entities.go)
    const val TRANSPORT_LOCAL = "local"
    const val TRANSPORT_SSH = "ssh"
    const val TRANSPORT_WSS = "wss"
    const val TRANSPORT_RELAY = "relay"

    // Workspace kinds (pkg/protocol/entities.go)
    const val WORKSPACE_KIND_GIT = "git"
    const val WORKSPACE_KIND_FOLDER = "folder"

    // Canonical artifact categories (pkg/protocol/office.go)
    const val ARTIFACT_CATEGORY_SPREADSHEET = "spreadsheet"
    const val ARTIFACT_CATEGORY_DOCUMENT = "document"
    const val ARTIFACT_CATEGORY_PRESENTATION = "presentation"
    const val ARTIFACT_CATEGORY_PDF = "pdf"
    const val ARTIFACT_CATEGORY_IMAGE = "image"
    const val ARTIFACT_CATEGORY_DATA = "data"
    const val ARTIFACT_CATEGORY_CODE = "code"
    const val ARTIFACT_CATEGORY_OTHER = "other"

    // Connection phases (internal/client/projection.go)
    const val PHASE_DISCONNECTED = "disconnected"
    const val PHASE_CONNECTING_LOCAL = "connecting_local"
    const val PHASE_CONNECTING_SSH = "connecting_ssh"
    const val PHASE_CONNECTING_WSS = "connecting_wss"
    const val PHASE_FALLBACK_RELAY = "fallback_relay"
    const val PHASE_SYNCING_SEQ = "syncing_seq"
    const val PHASE_LIVE = "live"

    // Session statuses
    const val SESSION_IDLE = "idle"
    const val SESSION_RUNNING = "running"
    const val SESSION_WAITING_APPROVAL = "waiting_approval"
    const val SESSION_ERROR = "error"
    const val SESSION_STOPPED = "stopped"

    // Unified turn.send delivery modes (pkg/protocol/methods.go)
    const val DELIVERY_AUTO = "auto"
    const val DELIVERY_STEER = "steer"
    const val DELIVERY_QUEUE = "queue"
    const val DELIVERY_INTERRUPT = "interrupt"

    // Access modes (pkg/protocol/entities.go)
    const val ACCESS_ASK = "ask"
    const val ACCESS_AUTO_EDIT = "auto_edit"
    const val ACCESS_FULL_AUTO = "full_auto"
    const val ACCESS_PLAN = "plan"

    // Harnesses (pkg/protocol/capabilities.go)
    const val HARNESS_OPENCODE = "opencode"
    const val HARNESS_AGY = "agy"
    const val HARNESS_CODEX = "codex"
    const val HARNESS_OMP = "omp"
    const val HARNESS_DROID = "droid"
    const val HARNESS_PTY = "pty"

    // Approval decisions
    const val DECISION_APPROVE_ONCE = "approve_once"
    const val DECISION_APPROVE_SESSION = "approve_session"
    const val DECISION_DENY = "deny"
    const val DECISION_ANSWER = "answer"

    // Approval kinds
    const val APPROVAL_COMMAND = "command"
    const val APPROVAL_FILE_EDIT = "file_edit"
    const val APPROVAL_NETWORK = "network"
    const val APPROVAL_MCP = "mcp"
    const val APPROVAL_QUESTION = "question"

    // Approval risk boundaries (pkg/protocol/events.go + pkg/protocol/boundary.go)
    const val BOUNDARY_WORKSPACE_WRITE = "workspace_write"
    const val BOUNDARY_OUTSIDE_WORKSPACE = "outside_workspace"
    const val BOUNDARY_NETWORK = "network"
    const val BOUNDARY_SECRETS = "secrets"
    const val BOUNDARY_DESTRUCTIVE_GIT = "destructive_git"
    const val BOUNDARY_COMMAND = "command"
    const val BOUNDARY_PEER_WAKE = "peer_wake"
    const val BOUNDARY_PEER_SPAWN = "peer_spawn"
    const val BOUNDARY_QUESTION = "question"

    // Peer collaboration policy & ambient modes (pkg/protocol/entities.go)
    const val PEER_POLICY_OFF = "off"
    const val PEER_POLICY_AMBIENT_READ = "ambient_read"
    const val PEER_POLICY_ASK_ON_WAKE = "ask_on_wake"
    const val PEER_POLICY_AUTO_COLLABORATE = "auto_collaborate"
    const val PEER_AMBIENT_OFF = "off"
    const val PEER_AMBIENT_DELTA = "delta"

    // Peer message kinds (pkg/protocol/entities.go)
    const val PEER_MSG_INFO = "info"
    const val PEER_MSG_QUESTION = "question"
    const val PEER_MSG_ANSWER = "answer"
    const val PEER_MSG_ALERT = "alert"
    const val PEER_MSG_HANDOFF = "handoff"
    const val PEER_MSG_CLAIM = "claim"
    const val PEER_MSG_SPAWN = "spawn"

    // Diff ordering, importance & patch line kinds (pkg/protocol/diff_order.go + patch.go)
    const val DIFF_ORDER_SMART = "smart"
    const val DIFF_ORDER_ALPHA = "alpha"
    const val DIFF_IMPORTANCE_CORE = "core"
    const val DIFF_IMPORTANCE_SUPPORTING = "supporting"
    const val DIFF_IMPORTANCE_MUTED = "muted"
    const val DIFF_LINE_CONTEXT = "context"
    const val DIFF_LINE_ADD = "add"
    const val DIFF_LINE_DEL = "del"
    const val DIFF_LINE_NO_NEWLINE = "no_newline"

    // Plan step statuses
    const val PLAN_PENDING = "pending"
    const val PLAN_IN_PROGRESS = "in_progress"
    const val PLAN_DONE = "done"
    const val PLAN_SKIPPED = "skipped"
    const val PLAN_FAILED = "failed"

    // Message roles
    const val ROLE_USER = "user"
    const val ROLE_ASSISTANT = "assistant"
    const val ROLE_SYSTEM = "system"

    // Optimistic kinds
    const val OPTIMISTIC_TURN_START = "turn.start"
    const val OPTIMISTIC_TURN_STEER = "turn.steer"

    // ContextAttachment kinds (pkg/protocol/entities.go)
    const val ATTACHMENT_FILE = "file"
    const val ATTACHMENT_SESSION = "session"
    const val CONTEXT_ATTACHMENT_ROLE = "role"

    // Activity categories (internal/client/activity_summary.go)
    const val ACTIVITY_CATEGORY_COMMAND = "command"
    const val ACTIVITY_CATEGORY_EDIT = "edit"
    const val ACTIVITY_CATEGORY_TOOL = "tool"
    const val ACTIVITY_CATEGORY_SUBAGENT = "subagent"

    // Activity access classifications (internal/client/activity_summary.go)
    const val ACTIVITY_ACCESS_READ = "read"
    const val ACTIVITY_ACCESS_WRITE = "write"
    const val ACTIVITY_ACCESS_EXECUTE = "execute"
    const val ACTIVITY_ACCESS_SUBAGENT = "subagent"

    // Normalized approval decision markers on tool calls / activity items
    const val APPROVAL_DECISION_ALLOWED_ONCE = "allowed_once"
    const val APPROVAL_DECISION_ALLOWED_SESSION = "allowed_session"
    const val APPROVAL_DECISION_DENIED = "denied"

    // Subagent collaboration kinds & phases (internal/client/subagent_collab.go)
    const val COLLAB_KIND_ASSIGNMENT = "assignment"
    const val COLLAB_KIND_FOLLOWUP = "followup"

    const val COLLAB_PHASE_PENDING = "pending"
    const val COLLAB_PHASE_DISPATCHED = "dispatched"
    const val COLLAB_PHASE_WORKING = "working"
    const val COLLAB_PHASE_REPORTED = "reported"
    const val COLLAB_PHASE_FAILED = "failed"

    // Layer 1 Shared Presenter constants (internal/client/presenter.go)
    const val TIMELINE_KIND_USER = "user"
    const val TIMELINE_KIND_ASSISTANT_TURN = "assistant_turn"
    const val TIMELINE_KIND_SYSTEM = "system"
    const val TIMELINE_KIND_PEER = "peer"
    const val TIMELINE_KIND_OPTIMISTIC = "optimistic"
    const val TIMELINE_KIND_SESSION_ERROR = "session_error"

    const val ATTENTION_REASON_APPROVAL = "approval"
    const val ATTENTION_REASON_ERROR = "error"

    // Sidebar session classification & sort (internal/client/sidebar_group.go)
    const val SIDEBAR_GROUP_KIND_PINNED = "pinned"
    const val SIDEBAR_GROUP_PROJECTS = "projects"
    const val SIDEBAR_GROUP_ATTENTION = "attention"
    const val SIDEBAR_GROUP_STATUS = "status"
    const val SIDEBAR_GROUP_HOST = "host"
    const val SIDEBAR_GROUP_HARNESS = "harness"
    const val SIDEBAR_GROUP_RECENT = "recent"

    const val SIDEBAR_SORT_UPDATED = "updated"
    const val SIDEBAR_SORT_CREATED = "created"
    const val SIDEBAR_SORT_MANUAL = "manual"

    const val SIDEBAR_STATUS_NEEDS_YOU = "needs_you"
    const val SIDEBAR_STATUS_WORKING = "working"
    const val SIDEBAR_STATUS_SETTLED = "settled"

    const val MERGE_STRATEGY_SQUASH = "squash"
    const val MERGE_STRATEGY_REBASE_FF = "rebase_ff"
    const val MERGE_ERR_NONE = ""
    const val MERGE_ERR_EMPTY = "empty"
    const val MERGE_ERR_BARE_MERGE_TITLE = "bare_merge_title"

    const val LIVE_STATUS_WAITING_APPROVAL = "waiting_approval"
    const val LIVE_STATUS_RUNNING = "running"
    const val LIVE_STATUS_WAITING_BACKGROUND = "waiting_background"
    const val LIVE_STATUS_IDLE = "idle"
    const val LIVE_STATUS_ERROR = "error"

    const val LIVE_PHASE_RUNNING = "running"
    const val LIVE_PHASE_WAITING_APPROVAL = "waiting_for_approval"
    const val LIVE_PHASE_WAITING_INPUT = "waiting_for_input"
    const val LIVE_PHASE_WAITING_BACKGROUND = "waiting_background"
    const val LIVE_PHASE_COMPLETED = "completed"
    const val LIVE_PHASE_FAILED = "failed"

    const val BG_ACTIVITY_COMMAND = "command"
    const val BG_ACTIVITY_SUBAGENT = "subagent"
    const val BG_ACTIVITY_TIMER = "timer"
    const val BG_ACTIVITY_PEER_WATCH = "peer_watch"
    const val BG_ACTIVITY_SWARM = "swarm"

    // Remote push device platforms, environments, and event kinds (pkg/protocol/push.go)
    const val PUSH_PLATFORM_APNS = "apns"
    const val PUSH_PLATFORM_FCM = "fcm"
    const val PUSH_ENV_PRODUCTION = "production"
    const val PUSH_ENV_SANDBOX = "sandbox"
    const val PUSH_EVENT_APPROVAL = "approval"
    const val PUSH_EVENT_INPUT = "input"
    const val PUSH_EVENT_DONE = "done"
    const val PUSH_EVENT_ERROR = "error"
    const val PUSH_EVENT_PEER_ALERT = "peer_alert"

    // Local usage statistics & subscription quota RPC methods, ranges, cost sources, and pricing sources (pkg/protocol/usage.go + quota.go + methods.go)
    const val METHOD_USAGE_SUMMARY = "usage.summary"
    const val METHOD_USAGE_QUOTAS = "usage.quotas"
    const val NOTIFY_USAGE_QUOTAS_UPDATED = "usage.quotas_updated"
    const val METHOD_ROLES_LIST = "roles.list"
    const val METHOD_ROLES_SET = "roles.set"

    // Built-in model role slugs & validation limits (pkg/protocol/roles.go)
    const val ROLE_BUILTIN_DEFAULT = "default"
    const val ROLE_BUILTIN_TASK = "task"
    const val ROLE_BUILTIN_REVIEW = "review"
    const val ROLE_BUILTIN_PLAN = "plan"
    const val ROLE_LEGACY_FAST = "fast"

    const val ROLE_UNAVAILABLE_NOT_CONFIGURED = "not_configured"
    const val ROLE_UNAVAILABLE_HARNESS_UNAVAILABLE = "harness_unavailable"
    const val ROLE_UNAVAILABLE_MODEL_NOT_FOUND = "model_not_found"
    const val ROLE_UNAVAILABLE_EFFORT_UNSUPPORTED = "effort_unsupported"

    const val MAX_ROLE_NAME_LEN = 32
    const val MAX_ROLE_WHEN_RUNES = 160
    const val MAX_ROLE_FALLBACKS = 4
    const val MAX_CUSTOM_ROLES = 32

    const val USAGE_RANGE_TODAY = "today"
    const val USAGE_RANGE_7D = "7d"
    const val USAGE_RANGE_30D = "30d"
    const val USAGE_RANGE_ALL = "all"

    const val USAGE_COST_SOURCE_REPORTED = "reported"
    const val USAGE_COST_SOURCE_ESTIMATED = "estimated"
    const val USAGE_COST_SOURCE_MIXED = "mixed"
    const val USAGE_COST_SOURCE_UNKNOWN = "unknown"

    const val USAGE_PRICING_SOURCE_ONLINE = "online"
    const val USAGE_PRICING_SOURCE_CACHE = "cache"
    const val USAGE_PRICING_SOURCE_BUILTIN = "builtin"

    // Subscription quota statuses, window health, provenance sources, and kinds (pkg/protocol/quota.go)
    const val QUOTA_STATUS_READY = "ready"
    const val QUOTA_STATUS_LOADING = "loading"
    const val QUOTA_STATUS_STALE = "stale"
    const val QUOTA_STATUS_AUTH_REQUIRED = "auth_required"
    const val QUOTA_STATUS_UNSUPPORTED = "unsupported"
    const val QUOTA_STATUS_UNAVAILABLE = "unavailable"
    const val QUOTA_STATUS_ERROR = "error"

    const val QUOTA_WINDOW_OK = "ok"
    const val QUOTA_WINDOW_WARNING = "warning"
    const val QUOTA_WINDOW_EXHAUSTED = "exhausted"
    const val QUOTA_WINDOW_RESET_PENDING = "reset_pending"
    const val QUOTA_WINDOW_UNKNOWN = "unknown"

    const val QUOTA_SOURCE_CODEX_RPC = "codex_rpc"
    const val QUOTA_SOURCE_CODEX_LIVE = "codex_live"
    const val QUOTA_SOURCE_AGY_CLI = "agy_cli"
    const val QUOTA_SOURCE_OMP_CLI = "omp_cli"
    const val QUOTA_SOURCE_DROID_LIMITS = "droid_limits"
    const val QUOTA_SOURCE_NONE = "none"

    const val QUOTA_WINDOW_KIND_5H = "5h"
    const val QUOTA_WINDOW_KIND_WEEKLY = "weekly"
    const val QUOTA_WINDOW_KIND_MONTHLY = "monthly"
    const val QUOTA_WINDOW_KIND_SPEND = "spend"
    const val QUOTA_WINDOW_KIND_CUSTOM = "custom"

    // Event types (pkg/protocol/events.go)
    const val EVENT_SESSION_CREATED = "session.created"
    const val EVENT_SESSION_UPDATED = "session.updated"
    const val EVENT_SESSION_BACKGROUND_UPDATED = "session.background_updated"
    const val EVENT_SESSION_DELETED = "session.deleted"
    const val EVENT_TURN_STARTED = "turn.started"
    const val EVENT_TURN_STEERED = "turn.steered"
    const val EVENT_TURN_QUEUED = "turn.queued"
    const val EVENT_TURN_COMPLETED = "turn.completed"
    const val EVENT_MESSAGE_DELTA = "message.delta"
    const val EVENT_MESSAGE_COMPLETED = "message.completed"
    const val EVENT_THOUGHT_DELTA = "thought.delta"
    const val EVENT_WORKLOG_ENTRY = "worklog.entry"
    const val EVENT_TOOL_STARTED = "tool.started"
    const val EVENT_TOOL_UPDATED = "tool.updated"
    const val EVENT_DIFF_UPDATED = "diff.updated"
    const val EVENT_PLAN_UPDATED = "plan.updated"
    const val EVENT_COMMANDS_UPDATED = "commands.updated"
    const val EVENT_APPROVAL_REQUESTED = "approval.requested"
    const val EVENT_APPROVAL_RESOLVED = "approval.resolved"
    const val EVENT_SESSION_ERROR = "session.error"
    const val EVENT_PEER_MESSAGE = "peer.message"
    const val EVENT_PEER_PRESENCE_UPDATED = "peer.presence_updated"
    const val EVENT_PEER_OVERLAP_UPDATED = "peer.overlap_updated"
    const val EVENT_PEER_POLICY_UPDATED = "peer.policy_updated"
    const val EVENT_ROLES_UPDATED = "roles.updated"

    // Error codes (pkg/protocol/errors.go)
    const val ERR_PARSE_ERROR = "ERR_PARSE_ERROR"
    const val ERR_INVALID_REQUEST = "ERR_INVALID_REQUEST"
    const val ERR_METHOD_NOT_FOUND = "ERR_METHOD_NOT_FOUND"
    const val ERR_INVALID_PARAMS = "ERR_INVALID_PARAMS"
    const val ERR_INTERNAL = "ERR_INTERNAL"
    const val ERR_UNAUTHORIZED = "ERR_UNAUTHORIZED"
    const val ERR_PAIRING_EXPIRED = "ERR_PAIRING_EXPIRED"
    const val ERR_PAIRING_INVALID_CODE = "ERR_PAIRING_INVALID_CODE"
    const val ERR_CERT_FINGERPRINT_MISMATCH = "ERR_CERT_FINGERPRINT_MISMATCH"
    const val ERR_RELAY_UNREACHABLE = "ERR_RELAY_UNREACHABLE"
    const val ERR_RELAY_ROUTE_NOT_FOUND = "ERR_RELAY_ROUTE_NOT_FOUND"
    const val ERR_RELAY_E2EE_AUTH_FAILED = "ERR_RELAY_E2EE_AUTH_FAILED"
    const val ERR_PROJECT_NOT_FOUND = "ERR_PROJECT_NOT_FOUND"
    const val ERR_GIT_CLONE_FAILED = "ERR_GIT_CLONE_FAILED"
    const val ERR_WORKTREE_NOT_FOUND = "ERR_WORKTREE_NOT_FOUND"
    const val ERR_WORKTREE_CONFLICT = "ERR_WORKTREE_CONFLICT"
    const val ERR_WORKTREE_DIRTY = "ERR_WORKTREE_DIRTY"
    const val ERR_SESSION_NOT_FOUND = "ERR_SESSION_NOT_FOUND"
    const val ERR_SESSION_BUSY = "ERR_SESSION_BUSY"
    const val ERR_HARNESS_UNAVAILABLE = "ERR_HARNESS_UNAVAILABLE"
    const val ERR_CAPABILITY_UNSUPPORTED = "ERR_CAPABILITY_UNSUPPORTED"
    const val ERR_APPROVAL_NOT_FOUND = "ERR_APPROVAL_NOT_FOUND"
    const val ERR_APPROVAL_EXPIRED = "ERR_APPROVAL_EXPIRED"
    const val ERR_ANTIGRAVITY_PRINT_BLOCKED = "ERR_ANTIGRAVITY_PRINT_BLOCKED"
    const val ERR_PEER_DISABLED = "ERR_PEER_DISABLED"
    const val ERR_PEER_HOP_LIMIT_EXCEEDED = "ERR_PEER_HOP_LIMIT_EXCEEDED"
    const val ERR_PEER_RATE_LIMITED = "ERR_PEER_RATE_LIMITED"
    const val ERR_PEER_SCOPE_DENIED = "ERR_PEER_SCOPE_DENIED"
    const val ERR_PEER_TARGET_NOT_WORKING = "ERR_PEER_TARGET_NOT_WORKING"
    const val ERR_QUOTA_EXHAUSTED = "ERR_QUOTA_EXHAUSTED"
    const val ERR_UPDATE_NOT_AVAILABLE = "ERR_UPDATE_NOT_AVAILABLE"
    const val ERR_UPDATE_CHECKSUM_MISMATCH = "ERR_UPDATE_CHECKSUM_MISMATCH"
    const val ERR_UPDATE_INVALID_MANIFEST = "ERR_UPDATE_INVALID_MANIFEST"
    const val ERR_HARNESS_UPGRADE_IN_PROGRESS = "ERR_HARNESS_UPGRADE_IN_PROGRESS"
    const val ERR_HARNESS_UPGRADE_BUSY_SESSIONS = "ERR_HARNESS_UPGRADE_BUSY_SESSIONS"
    const val ERR_HARNESS_UPGRADE_UNSUPPORTED = "ERR_HARNESS_UPGRADE_UNSUPPORTED"
    const val ERR_HARNESS_UPGRADE_FAILED = "ERR_HARNESS_UPGRADE_FAILED"

    // Harness upgrade lifecycle phases & update check statuses (pkg/protocol/harness_upgrade.go)
    const val HARNESS_UPGRADE_PHASE_IDLE = "idle"
    const val HARNESS_UPGRADE_PHASE_CHECKING = "checking"
    const val HARNESS_UPGRADE_PHASE_UPGRADING = "upgrading"
    const val HARNESS_UPGRADE_PHASE_SUCCEEDED = "succeeded"
    const val HARNESS_UPGRADE_PHASE_UP_TO_DATE = "up_to_date"
    const val HARNESS_UPGRADE_PHASE_FAILED = "failed"
    const val HARNESS_UPGRADE_PHASE_CANCELLED = "cancelled"
    const val HARNESS_UPGRADE_PHASE_UNSUPPORTED = "unsupported"

    const val HARNESS_CHECK_UNKNOWN = "unknown"
    const val HARNESS_CHECK_UPDATE_AVAILABLE = "update_available"
    const val HARNESS_CHECK_UP_TO_DATE = "up_to_date"
    const val HARNESS_CHECK_UNSUPPORTED = "unsupported"
    const val HARNESS_CHECK_ERROR = "error"

    // App self-update targets, sources, and download phases (pkg/protocol/update.go)
    const val UPDATE_TARGET_ANDROID = "android"
    const val UPDATE_TARGET_IOS = "ios"
    const val UPDATE_SOURCE_DAEMON = "daemon"
    const val UPDATE_SOURCE_EXTERNAL_MANIFEST = "external_manifest"
    const val UPDATE_PHASE_IDLE = "idle"
    const val UPDATE_PHASE_DOWNLOADING = "downloading"
    const val UPDATE_PHASE_VERIFYING = "verifying"
    const val UPDATE_PHASE_READY = "ready"
    const val UPDATE_PHASE_CANCELLED = "cancelled"
    const val UPDATE_PHASE_FAILED = "failed"
}

@Serializable
data class RelayEndpoint(
    @SerialName("relay_url") val relayUrl: String = "",
    @SerialName("route_id") val routeId: String = "",
    @SerialName("host_public_key_x25519") val hostPublicKeyX25519: String = "",
)

@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class PairingBundle(
    @SerialName("schema_version") val schemaVersion: String = ProtocolConstants.SCHEMA_VERSION,
    @SerialName("host_name") val hostName: String = "",
    @SerialName("wss_url") val wssUrl: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    @SerialName("wss_candidates") val wssCandidates: List<String> = emptyList(),
    @SerialName("cert_fingerprint_sha256") val certFingerprintSha256: String = "",
    val relay: RelayEndpoint? = null,
    @SerialName("one_time_code") val oneTimeCode: String = "",
    @SerialName("expires_at") val expiresAt: String = "",
) {
    val hasDirectWss: Boolean get() = wssUrl.isNotBlank()
    val hasRelayFallback: Boolean get() = relay != null && relay.relayUrl.isNotBlank() && relay.routeId.isNotBlank()
}

@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class HostInfo(
    val id: String = "",
    val name: String = "",
    val mode: String = ProtocolConstants.TRANSPORT_WSS,
    val address: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    @SerialName("address_candidates") val addressCandidates: List<String> = emptyList(),
    @SerialName("relay_url") val relayUrl: String = "",
    @SerialName("relay_route_id") val relayRouteId: String = "",
    @SerialName("cert_fingerprint_sha256") val certFingerprintSha256: String = "",
    @SerialName("host_public_key_x25519") val hostPublicKeyX25519: String = "",
    val connected: Boolean = false,
    @SerialName("daemon_version") val daemonVersion: String = "",
    @SerialName("zero_telemetry") val zeroTelemetry: Boolean = true,
)

@Serializable
data class Capabilities(
    @SerialName("can_steer") val canSteer: Boolean = false,
    @SerialName("can_resume") val canResume: Boolean = false,
    @SerialName("supports_thinking") val supportsThinking: Boolean = false,
    @SerialName("supports_approvals") val supportsApprovals: Boolean = false,
    @SerialName("supports_model_switch") val supportsModelSwitch: Boolean = false,
    @SerialName("supports_cancel") val supportsCancel: Boolean = false,
    @SerialName("can_fork") val canFork: Boolean = false,
)

@Serializable
data class ModelInfo(
    val id: String = "",
    @SerialName("display_name") val displayName: String = "",
    @SerialName("reasoning_effort") val reasoningEffort: String = "",
    val default: Boolean = false,
    val provider: String = "",
    val efforts: List<String> = emptyList(),
    @SerialName("context_window") val contextWindow: Long = 0L,
)

@Serializable
data class HarnessInfo(
    val kind: String = "",
    @SerialName("display_name") val displayName: String = "",
    val available: Boolean = false,
    val version: String = "",
    @SerialName("binary_path") val binaryPath: String = "",
    val capabilities: Capabilities = Capabilities(),
    val models: List<ModelInfo> = emptyList(),
    @SerialName("catalog_status") val catalogStatus: String = "",
    @SerialName("catalog_error") val catalogError: String = "",
    @SerialName("models_fetched_at") val modelsFetchedAt: String = "",
    @SerialName("short_label") val shortLabel: String = "",
    val brand: String = "",
    val order: Int = 0,
    @SerialName("supports_quotas") val supportsQuotas: Boolean = false,
    @SerialName("supports_upgrade") val supportsUpgrade: Boolean = false,
    @SerialName("supports_upgrade_check") val supportsUpgradeCheck: Boolean = false,
)

@Serializable
data class HarnessUpgradeState(
    val kind: String = "",
    val phase: String = ProtocolConstants.HARNESS_UPGRADE_PHASE_IDLE,
    @SerialName("check_status") val checkStatus: String = ProtocolConstants.HARNESS_CHECK_UNKNOWN,
    @SerialName("supports_check") val supportsCheck: Boolean = false,
    @SerialName("supports_upgrade") val supportsUpgrade: Boolean = false,
    val method: String = "",
    @SerialName("command_preview") val commandPreview: String = "",
    @SerialName("current_version") val currentVersion: String = "",
    @SerialName("latest_version") val latestVersion: String = "",
    @SerialName("previous_version") val previousVersion: String = "",
    @SerialName("active_sessions") val activeSessions: Int = 0,
    @SerialName("output_tail") val outputTail: String = "",
    @SerialName("error_code") val errorCode: String = "",
    @SerialName("error_message") val errorMessage: String = "",
    @SerialName("checked_at") val checkedAt: String? = null,
    @SerialName("started_at") val startedAt: String? = null,
    @SerialName("finished_at") val finishedAt: String? = null,
    @SerialName("updated_at") val updatedAt: String = "",
) {
    val isActive: Boolean
        get() = phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_CHECKING ||
            phase == ProtocolConstants.HARNESS_UPGRADE_PHASE_UPGRADING

    val hasUpdateAvailable: Boolean
        get() = checkStatus == ProtocolConstants.HARNESS_CHECK_UPDATE_AVAILABLE
}

@Serializable
data class HarnessUpgradeResult(
    @SerialName("host_id") val hostId: String = "",
    val states: List<HarnessUpgradeState> = emptyList(),
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class RPCError(
    val code: Int = 0,
    @SerialName("error_code") val errorCode: String = "",
    val message: String = "",
    val args: Map<String, JsonElement> = emptyMap(),
) {
    fun argString(key: String): String = (args[key] as? JsonPrimitive)?.contentOrNull.orEmpty()
}

private val quotaExhaustedNeedles: List<String> = listOf(
    "model_usage_exhausted",
    "usage_exhausted",
    "quota_exhausted",
    "quota exceeded",
    "exceeded your current quota",
    "insufficient_quota",
    "insufficient quota",
    "usage limit reached",
    "usage limit exceeded",
    "out of quota",
    "resource_exhausted",
    "credit balance is too low",
    "rate_limit_exceeded",
    "too many requests",
)

/**
 * Pure mirror of Go `pkg/protocol.IsQuotaExhaustedMessage`: reports whether a raw harness or
 * upstream error message indicates that model/subscription usage quota has been exhausted.
 */
fun isQuotaExhaustedMessage(message: String): Boolean {
    val lower = message.trim().lowercase()
    if (lower.isEmpty()) return false
    return quotaExhaustedNeedles.any { lower.contains(it) }
}

/**
 * Pure mirror of Go `pkg/protocol.IsQuotaExhaustedRPCError`: reports whether [error] represents
 * a model quota / usage exhaustion error (either canonical `ERR_QUOTA_EXHAUSTED` or a legacy
 * daemon error message matching known quota-exhausted needles).
 */
fun isQuotaExhaustedRpcError(error: RPCError?): Boolean {
    if (error == null) return false
    return error.errorCode == ProtocolConstants.ERR_QUOTA_EXHAUSTED ||
        isQuotaExhaustedMessage(error.message)
}

/**
 * Pure mirror of Go `internal/client.SyncProgressPercent`: computes the integer percentage
 * `[0, 100]` of an event-log catch-up replay from [localSeq] toward [targetSeq]. Returns `null`
 * when [targetSeq] is `<= 0` (target unknown yet), `100` once `localSeq >= targetSeq`, and caps
 * in-progress values (`localSeq < targetSeq`) at `99` so an unfinished sync never falsely reports
 * `100%`.
 */
fun calculateSyncProgressPercent(localSeq: Long, targetSeq: Long): Int? {
    if (targetSeq <= 0L) return null
    if (localSeq <= 0L) return 0
    if (localSeq >= targetSeq) return 100
    val pct = if (localSeq <= Long.MAX_VALUE / 100L) {
        (localSeq * 100L) / targetSeq
    } else {
        localSeq / (targetSeq / 100L)
    }
    return pct.coerceIn(0L, 99L).toInt()
}

@Serializable
data class HostState(
    val host: HostInfo = HostInfo(),
    @SerialName("active_mode") val activeMode: String = "",
    val phase: String = ProtocolConstants.PHASE_DISCONNECTED,
    val hydrating: Boolean = false,
    @SerialName("sync_local_seq") val syncLocalSeq: Long = 0L,
    @SerialName("sync_target_seq") val syncTargetSeq: Long = 0L,
    @SerialName("last_error") val lastError: RPCError? = null,
    val harnesses: List<HarnessInfo> = emptyList(),
    @SerialName("harness_upgrades") val harnessUpgrades: List<HarnessUpgradeState> = emptyList(),
    val roles: List<ResolvedModelRole> = emptyList(),
    @SerialName("usage_quotas") val usageQuotas: UsageQuotasResult? = null,
    @SerialName("hosted_updates") val hostedUpdates: List<AppUpdateRelease> = emptyList(),
    @SerialName("updates_dir") val updatesDir: String = "",
    @SerialName("updates_url") val updatesUrl: String = "",
    @SerialName("auto_reconnect_active") val autoReconnectActive: Boolean = false,
) {
    val effectiveMode: String get() = activeMode.ifBlank { host.mode }
    val isLive: Boolean get() = phase == ProtocolConstants.PHASE_LIVE
    val isSyncing: Boolean get() = phase == ProtocolConstants.PHASE_SYNCING_SEQ
    val syncProgressPercent: Int?
        get() = calculateSyncProgressPercent(syncLocalSeq, syncTargetSeq)
    val syncProgressFraction: Float?
        get() = if (syncTargetSeq > 0L) {
            (syncLocalSeq.toFloat() / syncTargetSeq.toFloat()).coerceIn(0f, 1f)
        } else {
            null
        }
    val isConnecting: Boolean
        get() = phase == ProtocolConstants.PHASE_CONNECTING_LOCAL ||
            phase == ProtocolConstants.PHASE_CONNECTING_SSH ||
            phase == ProtocolConstants.PHASE_CONNECTING_WSS ||
            phase == ProtocolConstants.PHASE_FALLBACK_RELAY
    val isConnectingOrSyncing: Boolean get() = isConnecting || isSyncing
}

@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class ModelRoleTarget(
    val harness: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    val model: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    val effort: String = "",
) {
    fun normalized(): ModelRoleTarget = ModelRoleTarget(
        harness = harness.trim().lowercase(),
        model = model.trim(),
        effort = effort.trim().lowercase(),
    )

    val isEmpty: Boolean
        get() = harness.trim().isEmpty() && model.trim().isEmpty()
}

@OptIn(ExperimentalSerializationApi::class)
@Serializable
data class ModelRoleConfig(
    val harness: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    val model: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    val effort: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    @SerialName("access_mode") val accessMode: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    @SerialName("when") val whenHint: String = "",
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    val ephemeral: Boolean? = null,
    @EncodeDefault(EncodeDefault.Mode.NEVER)
    val fallback: List<ModelRoleTarget> = emptyList(),
)

@Serializable
data class ResolvedModelRole(
    val name: String = "",
    val builtin: Boolean = false,
    val configured: Boolean = false,
    val target: ModelRoleTarget = ModelRoleTarget(),
    val fallback: List<ModelRoleTarget> = emptyList(),
    @SerialName("effective_target") val effectiveTarget: ModelRoleTarget = ModelRoleTarget(),
    @SerialName("fallback_used") val fallbackUsed: Boolean = false,
    val available: Boolean = false,
    @SerialName("unavailable_reason") val unavailableReason: String = "",
    @SerialName("access_mode") val accessMode: String = "",
    @SerialName("when") val whenHint: String = "",
    val ephemeral: Boolean = false,
)

@Serializable
data class RolesListResult(
    val roles: List<ResolvedModelRole> = emptyList(),
)

@Serializable
data class RolesSetResult(
    val roles: List<ResolvedModelRole> = emptyList(),
)

/**
 * Pure Kotlin Multiplatform mirror of Go `pkg/protocol/roles.go` validation & defaults.
 */
object ModelRoleRules {
    val builtinRoleNames: List<String> = listOf(
        ProtocolConstants.ROLE_BUILTIN_DEFAULT,
        ProtocolConstants.ROLE_BUILTIN_TASK,
        ProtocolConstants.ROLE_BUILTIN_REVIEW,
        ProtocolConstants.ROLE_BUILTIN_PLAN,
    )

    val structuredHarnessKinds: List<String>
        get() = HarnessRegistry.builtinStructuredKinds

    val effortOptions: List<String> = listOf(
        "",
        "low",
        "medium",
        "high",
        "xhigh",
    )

    val accessModeOptions: List<String> = listOf(
        "",
        ProtocolConstants.ACCESS_PLAN,
        ProtocolConstants.ACCESS_ASK,
        ProtocolConstants.ACCESS_AUTO_EDIT,
        ProtocolConstants.ACCESS_FULL_AUTO,
    )

    private val roleNameRegex = Regex("^[a-z0-9][a-z0-9_-]{0,31}$")

    fun normalizeRoleName(raw: String): String = raw.trim().lowercase()

    fun canonicalRoleName(raw: String): String {
        val name = normalizeRoleName(raw)
        return if (name == ProtocolConstants.ROLE_LEGACY_FAST) {
            ProtocolConstants.ROLE_BUILTIN_TASK
        } else {
            name
        }
    }

    fun normalizeRoleConfigMap(
        configs: Map<String, ModelRoleConfig>,
    ): LinkedHashMap<String, ModelRoleConfig> {
        val out = LinkedHashMap<String, ModelRoleConfig>()
        configs.forEach { (rawKey, cfg) ->
            val norm = normalizeRoleName(rawKey)
            if (norm.isEmpty() || norm == ProtocolConstants.ROLE_LEGACY_FAST) return@forEach
            out[norm] = cfg
        }
        configs.forEach { (rawKey, cfg) ->
            if (normalizeRoleName(rawKey) != ProtocolConstants.ROLE_LEGACY_FAST) return@forEach
            if (!out.containsKey(ProtocolConstants.ROLE_BUILTIN_TASK)) {
                out[ProtocolConstants.ROLE_BUILTIN_TASK] = cfg
            }
        }
        return out
    }

    fun isBuiltinRole(raw: String): Boolean = canonicalRoleName(raw) in builtinRoleNames

    fun isValidRoleName(raw: String): Boolean {
        val norm = normalizeRoleName(raw)
        return norm.isNotEmpty() && norm.length <= ProtocolConstants.MAX_ROLE_NAME_LEN && roleNameRegex.matches(norm)
    }

    fun isStructuredHarness(raw: String): Boolean =
        HarnessRegistry.isStructuredKind(raw)

    fun defaultRoleEphemeral(role: String): Boolean =
        when (canonicalRoleName(role)) {
            ProtocolConstants.ROLE_BUILTIN_DEFAULT -> false
            else -> true
        }

    fun defaultRoleAccessMode(role: String): String =
        when (canonicalRoleName(role)) {
            ProtocolConstants.ROLE_BUILTIN_REVIEW,
            ProtocolConstants.ROLE_BUILTIN_PLAN,
            -> ProtocolConstants.ACCESS_PLAN
            else -> ""
        }

    fun toConfigMap(resolved: List<ResolvedModelRole>): LinkedHashMap<String, ModelRoleConfig> {
        val raw = LinkedHashMap<String, ModelRoleConfig>()
        resolved.forEach { role ->
            val key = normalizeRoleName(role.name)
            if (key.isEmpty() || !role.configured) return@forEach
            val target = role.target.normalized()
            if (target.harness.isEmpty()) return@forEach
            raw[key] = ModelRoleConfig(
                harness = target.harness,
                model = target.model,
                effort = target.effort,
                accessMode = role.accessMode.trim().lowercase(),
                whenHint = role.whenHint.trim(),
                ephemeral = role.ephemeral,
                fallback = role.fallback.map { it.normalized() }.filter { it.harness.isNotEmpty() }
                    .take(ProtocolConstants.MAX_ROLE_FALLBACKS),
            )
        }
        return normalizeRoleConfigMap(raw)
    }

    private val validEffortLevels = setOf(
        "off", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra",
    )

    private fun normalizeEffortLevel(raw: String): String {
        val norm = raw.trim().lowercase()
        return if (norm in validEffortLevels) norm else ""
    }

    fun resolveRoles(
        configs: Map<String, ModelRoleConfig>,
        harnesses: List<HarnessInfo>,
    ): List<ResolvedModelRole> {
        val normalizedConfigs = normalizeRoleConfigMap(configs)
        val harnessByKind = harnesses.associateBy { it.kind.trim().lowercase() }

        fun evaluateTarget(t: ModelRoleTarget): Triple<ModelRoleTarget, Boolean, String> {
            val norm = t.normalized()
            val h = norm.harness
            if (!isStructuredHarness(h)) {
                return Triple(ModelRoleTarget(), false, ProtocolConstants.ROLE_UNAVAILABLE_HARNESS_UNAVAILABLE)
            }
            val info = harnessByKind[h]
            if (info == null || !info.available) {
                return Triple(ModelRoleTarget(), false, ProtocolConstants.ROLE_UNAVAILABLE_HARNESS_UNAVAILABLE)
            }
            var eff = norm
            if (eff.effort.isNotEmpty()) {
                val canonical = normalizeEffortLevel(eff.effort)
                if (canonical.isEmpty()) {
                    return Triple(ModelRoleTarget(), false, ProtocolConstants.ROLE_UNAVAILABLE_EFFORT_UNSUPPORTED)
                }
                eff = eff.copy(effort = canonical)
            }
            if (info.catalogStatus.equals("ready", ignoreCase = true) && info.models.isNotEmpty()) {
                var matched: ModelInfo? = null
                if (eff.model.isNotEmpty()) {
                    matched = info.models.firstOrNull { it.id == eff.model }
                    if (matched == null) {
                        matched = info.models.firstOrNull {
                            it.id.equals(eff.model, ignoreCase = true) ||
                                it.displayName.trim().equals(eff.model, ignoreCase = true)
                        }
                        if (matched != null) {
                            eff = eff.copy(model = matched.id)
                        }
                    }
                    if (matched == null) {
                        return Triple(ModelRoleTarget(), false, ProtocolConstants.ROLE_UNAVAILABLE_MODEL_NOT_FOUND)
                    }
                } else if (eff.effort.isNotEmpty()) {
                    matched = info.models.firstOrNull { it.default } ?: info.models.first()
                }
                if (eff.effort.isNotEmpty() && matched != null && matched.efforts.isNotEmpty()) {
                    val supported = matched.efforts.any { cand ->
                        normalizeEffortLevel(cand) == eff.effort ||
                            cand.trim().equals(eff.effort, ignoreCase = true)
                    }
                    if (!supported) {
                        return Triple(ModelRoleTarget(), false, ProtocolConstants.ROLE_UNAVAILABLE_EFFORT_UNSUPPORTED)
                    }
                }
            }
            return Triple(eff, true, "")
        }

        fun buildResolved(name: String, builtin: Boolean, cfg: ModelRoleConfig?): ResolvedModelRole {
            val defaultEph = defaultRoleEphemeral(name)
            val defaultMode = defaultRoleAccessMode(name)
            if (cfg == null || cfg.harness.trim().isEmpty()) {
                return ResolvedModelRole(
                    name = name,
                    builtin = builtin,
                    configured = false,
                    available = false,
                    unavailableReason = ProtocolConstants.ROLE_UNAVAILABLE_NOT_CONFIGURED,
                    accessMode = defaultMode,
                    ephemeral = defaultEph,
                )
            }
            val primary = ModelRoleTarget(
                harness = cfg.harness,
                model = cfg.model,
                effort = cfg.effort,
            ).normalized()
            val fallbacks = cfg.fallback.map { it.normalized() }
                .filter { it.harness.isNotEmpty() }
                .take(ProtocolConstants.MAX_ROLE_FALLBACKS)
            val (primaryEff, primaryOk, primaryReason) = evaluateTarget(primary)
            var effective = primaryEff
            var fallbackUsed = false
            var available = primaryOk
            var unavailableReason = primaryReason
            if (!primaryOk) {
                for (fb in fallbacks) {
                    val (fbEff, fbOk, _) = evaluateTarget(fb)
                    if (fbOk) {
                        effective = fbEff
                        fallbackUsed = true
                        available = true
                        unavailableReason = ""
                        break
                    }
                }
            }
            return ResolvedModelRole(
                name = name,
                builtin = builtin,
                configured = true,
                target = primary,
                fallback = fallbacks,
                effectiveTarget = if (available) effective else ModelRoleTarget(),
                fallbackUsed = fallbackUsed,
                available = available,
                unavailableReason = if (available) "" else unavailableReason,
                accessMode = cfg.accessMode.trim().lowercase().ifEmpty { defaultMode },
                whenHint = cfg.whenHint.trim().take(ProtocolConstants.MAX_ROLE_WHEN_RUNES),
                ephemeral = cfg.ephemeral ?: defaultEph,
            )
        }

        val result = ArrayList<ResolvedModelRole>(builtinRoleNames.size + normalizedConfigs.size)
        builtinRoleNames.forEach { slot ->
            result.add(buildResolved(slot, builtin = true, cfg = normalizedConfigs[slot]))
        }
        normalizedConfigs.keys
            .filterNot { it in builtinRoleNames }
            .sorted()
            .forEach { customName ->
                result.add(buildResolved(customName, builtin = false, cfg = normalizedConfigs[customName]))
            }
        return result
    }

    /**
     * Pure Kotlin Multiplatform mirror of Go `pkg/protocol.DelegatableRoles`.
     * Filters resolved host model roles to non-default roles that are configured and
     * currently available with a concrete structured harness target, deduplicating by
     * canonical role slug and preserving canonical UI order.
     */
    fun delegatableRoles(roles: List<ResolvedModelRole>): List<ResolvedModelRole> {
        if (roles.isEmpty()) return emptyList()
        val out = ArrayList<ResolvedModelRole>(roles.size)
        val seen = HashSet<String>(roles.size)
        for (r in roles) {
            if (!r.configured || !r.available) continue
            val name = canonicalRoleName(r.name)
            if (name.isEmpty() || name == ProtocolConstants.ROLE_BUILTIN_DEFAULT) continue
            if (name in seen) continue
            val target = r.effectiveTarget.normalized()
            if (!isStructuredHarness(target.harness)) continue
            seen.add(name)
            out.add(
                r.copy(
                    name = name,
                    effectiveTarget = target,
                ),
            )
        }
        return out
    }

    /**
     * Pure Kotlin Multiplatform mirror of Go `pkg/protocol.FormatRoleTargetSummary`.
     * Formats a concise human-readable target label for a role's effective target
     * (e.g. `"droid/deepseek-v4.1-flash-1017"` or `"codex/gpt-5.3-codex · medium"`).
     */
    fun formatRoleTargetSummary(target: ModelRoleTarget): String {
        val n = target.normalized()
        val base = buildString {
            append(n.harness)
            if (n.model.isNotEmpty()) {
                if (isNotEmpty()) append('/')
                append(n.model)
            }
        }
        return if (n.effort.isNotEmpty() && base.isNotEmpty()) {
            "$base · ${n.effort}"
        } else {
            base
        }
    }
}

@Serializable
data class Project(
    val id: String = "",
    @SerialName("host_id") val hostId: String = "",
    val name: String = "",
    @SerialName("root_path") val rootPath: String = "",
    @SerialName("default_branch") val defaultBranch: String = "",
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("icon_png_base64") val iconPngBase64: String = "",
    @SerialName("icon_hash") val iconHash: String = "",
    @SerialName("icon_source") val iconSource: String = "",
    @SerialName("workspace_kind") val workspaceKind: String = ProtocolConstants.WORKSPACE_KIND_GIT,
    @SerialName("sort_order") val sortOrder: Int = 0,
) {
    val isGit: Boolean
        get() = workspaceKind.isBlank() || workspaceKind == ProtocolConstants.WORKSPACE_KIND_GIT

    val effectiveWorkspaceKind: String
        get() = if (workspaceKind == ProtocolConstants.WORKSPACE_KIND_FOLDER) {
            ProtocolConstants.WORKSPACE_KIND_FOLDER
        } else {
            ProtocolConstants.WORKSPACE_KIND_GIT
        }
}

@Serializable
data class WorktreeInfo(
    val id: String = "",
    @SerialName("project_id") val projectId: String = "",
    val name: String = "",
    val path: String = "",
    val branch: String = "",
    @SerialName("base_branch") val baseBranch: String = "",
    @SerialName("head_commit") val headCommit: String = "",
    val additions: Int = 0,
    val deletions: Int = 0,
    @SerialName("changed_files") val changedFiles: Int = 0,
    @SerialName("is_main") val isMain: Boolean = false,
    val dirty: Boolean = false,
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class BranchRef(
    val name: String = "",
    val current: Boolean = false,
    @SerialName("is_default") val isDefault: Boolean = false,
    @SerialName("worktree_id") val worktreeId: String = "",
    @SerialName("worktree_path") val worktreePath: String = "",
)

@Serializable
data class SessionSourceContext(
    @SerialName("repo_root") val repoRoot: String = "",
    @SerialName("worktree_path") val worktreePath: String = "",
    val branch: String = "",
    @SerialName("head_sha") val headSha: String = "",
    @SerialName("captured_at") val capturedAt: String = "",
)

@Serializable
data class Session(
    val id: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("worktree_id") val worktreeId: String = "",
    @SerialName("host_id") val hostId: String = "",
    val title: String = "",
    val harness: String = "",
    val model: String = "",
    @SerialName("access_mode") val accessMode: String = ProtocolConstants.ACCESS_FULL_AUTO,
    val status: String = ProtocolConstants.SESSION_IDLE,
    val capabilities: Capabilities = Capabilities(),
    @SerialName("last_seq") val lastSeq: Long = 0L,
    @SerialName("unread_approvals") val unreadApprovals: Int = 0,
    val unread: Boolean = false,
    val muted: Boolean = false,
    val additions: Int = 0,
    val deletions: Int = 0,
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("reasoning_effort") val reasoningEffort: String = "",
    val archived: Boolean = false,
    @SerialName("source_context") val sourceContext: SessionSourceContext? = null,
    @SerialName("parent_session_id") val parentSessionId: String = "",
    val pinned: Boolean = false,
    val role: String = "",
    val ephemeral: Boolean = false,
    @SerialName("last_turn_harness") val lastTurnHarness: String = "",
    @SerialName("used_harnesses") val usedHarnesses: List<String> = emptyList(),
    @SerialName("last_completed_at") val lastCompletedAt: String? = null,
    @SerialName("background_subagents") val backgroundSubagents: Int = 0,
    @SerialName("background_tools") val backgroundTools: Int = 0,
    @SerialName("background_activities") val backgroundActivities: List<BackgroundActivity> = emptyList(),
)

@Serializable
data class BackgroundActivity(
    val id: String = "",
    val kind: String = ProtocolConstants.BG_ACTIVITY_COMMAND,
    val title: String = "",
    @SerialName("source_tool_id") val sourceToolId: String = "",
    @SerialName("child_session_id") val childSessionId: String = "",
    @SerialName("started_at_ms") val startedAtMs: Long = 0L,
    @SerialName("timeout_at_ms") val timeoutAtMs: Long = 0L,
) {
    val isSubagentKind: Boolean
        get() {
            val k = kind.trim().lowercase()
            return k == ProtocolConstants.BG_ACTIVITY_SUBAGENT || k == ProtocolConstants.BG_ACTIVITY_SWARM
        }
}

fun Session.hasBackgroundActivity(): Boolean =
    backgroundActivities.isNotEmpty() || backgroundSubagents > 0 || backgroundTools > 0

@Serializable
data class SessionDigest(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("last_seq") val lastSeq: Long = 0L,
    val status: String = ProtocolConstants.SESSION_IDLE,
    val title: String = "",
    val summary: String = "",
    @SerialName("active_tool") val activeTool: String = "",
    @SerialName("pending_approval") val pendingApproval: ApprovalRequest? = null,
    val additions: Int = 0,
    val deletions: Int = 0,
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("overlap_count") val overlapCount: Int = 0,
    @SerialName("unread_peer_count") val unreadPeerCount: Int = 0,
    val role: String = "",
    val ephemeral: Boolean = false,
    @SerialName("last_turn_harness") val lastTurnHarness: String = "",
    @SerialName("used_harnesses") val usedHarnesses: List<String> = emptyList(),
    @SerialName("last_completed_at") val lastCompletedAt: String? = null,
    @SerialName("background_subagents") val backgroundSubagents: Int = 0,
    @SerialName("background_tools") val backgroundTools: Int = 0,
    @SerialName("background_activities") val backgroundActivities: List<BackgroundActivity> = emptyList(),
)

@Serializable
data class ContextAttachment(
    val kind: String = "",
    val path: String = "",
    @SerialName("start_line") val startLine: Int = 0,
    @SerialName("end_line") val endLine: Int = 0,
    val content: String = "",
)

@Serializable
data class ContextHandoffPacket(
    @SerialName("source_session_id") val sourceSessionId: String = "",
    @SerialName("source_harness") val sourceHarness: String = "",
    @SerialName("target_harness") val targetHarness: String = "",
    val mode: String = "",
    @SerialName("from_seq") val fromSeq: Long = 0L,
    @SerialName("to_seq") val toSeq: Long = 0L,
    @SerialName("token_cap") val tokenCap: Int = 0,
    @SerialName("estimated_tokens") val estimatedTokens: Int = 0,
    @SerialName("included_items") val includedItems: Int = 0,
    @SerialName("omitted_items") val omittedItems: Int = 0,
    @SerialName("original_request") val originalRequest: String = "",
    @SerialName("changed_files") val changedFiles: List<String> = emptyList(),
    @SerialName("plan_steps") val planSteps: List<PlanStep> = emptyList(),
    @SerialName("prompt_text") val promptText: String = "",
    @SerialName("generated_at") val generatedAt: String = "",
)

@Serializable
data class MemoryRecord(
    val id: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val scope: String = "",
    val key: String = "",
    val content: String = "",
    val tags: List<String> = emptyList(),
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class InlineAnnotation(
    val id: String = "",
    @SerialName("file_path") val filePath: String = "",
    val side: String = "new",
    val line: Int = 0,
    @SerialName("hunk_index") val hunkIndex: Int = 0,
    val comment: String = "",
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class TokenUsage(
    @SerialName("input_tokens") val inputTokens: Long = 0L,
    @SerialName("output_tokens") val outputTokens: Long = 0L,
    @SerialName("reasoning_tokens") val reasoningTokens: Long = 0L,
    @SerialName("cached_tokens") val cachedTokens: Long = 0L,
    @SerialName("cache_write_tokens") val cacheWriteTokens: Long = 0L,
    @SerialName("cost_usd") val costUsd: Double = 0.0,
    @SerialName("cost_source") val costSource: String = "",
    @SerialName("context_tokens") val contextTokens: Long = 0L,
    @SerialName("context_window") val contextWindow: Long = 0L,
)

@Serializable
data class TimelineMessage(
    val id: String = "",
    val seq: Long = 0L,
    @SerialName("turn_id") val turnId: String = "",
    val role: String = ProtocolConstants.ROLE_ASSISTANT,
    val content: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    val annotations: List<InlineAnnotation> = emptyList(),
    val steered: Boolean = false,
    val streaming: Boolean = false,
    @SerialName("client_msg_id") val clientMsgId: String = "",
    val timestamp: String = "",
    val harness: String = "",
    @SerialName("last_seq") val lastSeq: Long = 0L,
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("stop_reason") val stopReason: String = "",
)

@Serializable
data class ThoughtBlock(
    @SerialName("thought_id") val thoughtId: String = "",
    val seq: Long = 0L,
    @SerialName("last_seq") val lastSeq: Long = 0L,
    @SerialName("turn_id") val turnId: String = "",
    val content: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    val completed: Boolean = false,
    val timestamp: String = "",
)

@Serializable
data class SubagentRunMeta(
    @SerialName("child_session_id") val childSessionId: String = "",
    val role: String = "",
    val harness: String = "",
    val model: String = "",
    @SerialName("reasoning_effort") val reasoningEffort: String = "",
    val ephemeral: Boolean = false,
    val prompt: String = "",
    @SerialName("final_reply") val finalReply: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    @SerialName("active_stream_ms") val activeStreamMs: Long = 0L,
    @SerialName("ttft_ms") val ttftMs: Long = 0L,
    @SerialName("tokens_per_sec") val tokensPerSec: Double = 0.0,
    val usage: TokenUsage? = null,
)

@Serializable
data class WorkLogPayload(
    @SerialName("entry_id") val entryId: String = "",
    @SerialName("turn_id") val turnId: String = "",
    val kind: String = "",
    val title: String = "",
    val summary: String = "",
    @SerialName("file_paths") val filePaths: List<String> = emptyList(),
    val additions: Int = 0,
    val deletions: Int = 0,
    val status: String = "",
    val subagent: SubagentRunMeta? = null,
    val seq: Long = 0L,
)

@Serializable
data class FileLocation(
    val path: String = "",
    @SerialName("start_line") val startLine: Int = 0,
    @SerialName("end_line") val endLine: Int = 0,
) {
    fun formatCompact(): String =
        if (startLine > 0) "$path:L$startLine" else path
}

@Serializable
data class ToolCallState(
    @SerialName("tool_call_id") val toolCallId: String = "",
    val seq: Long = 0L,
    @SerialName("last_seq") val lastSeq: Long = 0L,
    @SerialName("turn_id") val turnId: String = "",
    val name: String = "",
    val kind: String = "",
    val input: JsonElement? = null,
    val output: String = "",
    val locations: List<FileLocation> = emptyList(),
    val additions: Int = 0,
    val deletions: Int = 0,
    val status: String = "",
    @SerialName("approval_decision") val approvalDecision: String = "",
    val timestamp: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
)

@Serializable
data class CollabBriefSection(
    val kind: String = "",
    val heading: String = "",
    val body: String = "",
)

@Serializable
data class CollabSubTask(
    val name: String = "",
    val agent: String = "",
    val task: String = "",
)

@Serializable
data class CollabUpdate(
    val text: String = "",
    val at: String = "",
)

@Serializable
data class CollabFollowUp(
    @SerialName("item_id") val itemId: String = "",
    val text: String = "",
    val at: String = "",
)

@Serializable
data class SubagentTelemetry(
    @SerialName("cost_usd") val costUsd: Double = 0.0,
    @SerialName("cost_source") val costSource: String = "",
    @SerialName("tokens_per_sec") val tokensPerSec: Double = 0.0,
    @SerialName("throughput_tier") val throughputTier: String = "",
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("input_tokens") val inputTokens: Long = 0L,
    @SerialName("output_tokens") val outputTokens: Long = 0L,
    @SerialName("reasoning_tokens") val reasoningTokens: Long = 0L,
    @SerialName("cached_tokens") val cachedTokens: Long = 0L,
    @SerialName("cache_write_tokens") val cacheWriteTokens: Long = 0L,
    @SerialName("duration_ms") val durationMs: Long = 0L,
    @SerialName("active_stream_ms") val activeStreamMs: Long = 0L,
    @SerialName("ttft_ms") val ttftMs: Long = 0L,
)

@Serializable
data class SubagentCollab(
    val kind: String = "",
    @SerialName("child_session_id") val childSessionId: String = "",
    val role: String = "",
    val harness: String = "",
    @SerialName("display_name") val displayName: String = "",
    @SerialName("name_source") val nameSource: String = "",
    val monogram: String = "",
    val ordinal: Int = 0,
    @SerialName("tone_index") val toneIndex: Int = 0,
    val summary: String = "",
    val brief: String = "",
    @SerialName("brief_sections") val briefSections: List<CollabBriefSection> = emptyList(),
    @SerialName("brief_truncated") val briefTruncated: Boolean = false,
    @SerialName("brief_original_bytes") val briefOriginalBytes: Int = 0,
    @SerialName("sub_tasks") val subTasks: List<CollabSubTask> = emptyList(),
    @SerialName("type_code") val typeCode: String = "",
    @SerialName("type_raw") val typeRaw: String = "",
    @SerialName("model_code") val modelCode: String = "",
    @SerialName("model_raw") val modelRaw: String = "",
    @SerialName("model_display") val modelDisplay: String = "",
    val effort: String = "",
    val ephemeral: Boolean = false,
    @SerialName("workspace_code") val workspaceCode: String = "",
    val phase: String = "",
    @SerialName("conversation_id") val conversationId: String = "",
    val updates: List<CollabUpdate> = emptyList(),
    val handoff: String = "",
    @SerialName("follow_ups") val followUps: List<CollabFollowUp> = emptyList(),
    val recipient: String = "",
    @SerialName("linked_item_id") val linkedItemId: String = "",
    val metrics: SubagentTelemetry? = null,
)

@Serializable
data class ActivityItem(
    val id: String = "",
    @SerialName("turn_id") val turnId: String = "",
    val seq: Long = 0L,
    val category: String = ProtocolConstants.ACTIVITY_CATEGORY_TOOL,
    @SerialName("access_kind") val accessKind: String = "",
    val kind: String = "",
    val name: String = "",
    val title: String = "",
    val command: String = "",
    val summary: String = "",
    @SerialName("input_text") val inputText: String = "",
    val output: String = "",
    val locations: List<FileLocation> = emptyList(),
    @SerialName("file_paths") val filePaths: List<String> = emptyList(),
    val additions: Int = 0,
    val deletions: Int = 0,
    val status: String = "",
    @SerialName("approval_decision") val approvalDecision: String = "",
    val active: Boolean = false,
    @SerialName("started_at") val startedAt: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    val collab: SubagentCollab? = null,
)

@Serializable
data class ActivitySummary(
    @SerialName("command_count") val commandCount: Int = 0,
    @SerialName("tool_count") val toolCount: Int = 0,
    @SerialName("edited_file_count") val editedFileCount: Int = 0,
    @SerialName("subagent_count") val subagentCount: Int = 0,
    @SerialName("total_count") val totalCount: Int = 0,
    @SerialName("active_count") val activeCount: Int = 0,
    @SerialName("active_command_count") val activeCommandCount: Int = 0,
    @SerialName("failed_count") val failedCount: Int = 0,
    @SerialName("edited_files") val editedFiles: List<String> = emptyList(),
    val items: List<ActivityItem> = emptyList(),
) {
    val hasActivity: Boolean
        get() = totalCount > 0 || items.isNotEmpty()

    fun activeItems(): List<ActivityItem> =
        if (activeCount == 0 || items.isEmpty()) emptyList() else items.filter { it.active }

    fun subagentItems(): List<ActivityItem> =
        if (subagentCount == 0 || items.isEmpty()) {
            emptyList()
        } else {
            items.filter {
                it.category == ProtocolConstants.ACTIVITY_CATEGORY_SUBAGENT &&
                    it.collab?.kind != ProtocolConstants.COLLAB_KIND_FOLLOWUP
            }
        }
}

@Serializable
data class TurnSummary(
    @SerialName("turn_id") val turnId: String = "",
    @SerialName("stop_reason") val stopReason: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    val usage: TokenUsage? = null,
    val completed: Boolean = false,
    @SerialName("started_at") val startedAt: String = "",
    @SerialName("first_token_at") val firstTokenAt: String = "",
    @SerialName("last_token_at") val lastTokenAt: String = "",
    @SerialName("active_stream_ms") val activeStreamMs: Long = 0L,
    @SerialName("streamed_token_units") val streamedTokenUnits: Long = 0L,
    @SerialName("estimated_output_tokens") val estimatedOutputTokens: Long = 0L,
    @SerialName("live_tokens_per_sec") val liveTokensPerSec: Double = 0.0,
    val model: String = "",
    @SerialName("completed_seq") val completedSeq: Long = 0L,
    @SerialName("completed_at") val completedAt: String = "",
    @SerialName("last_activity_at") val lastActivityAt: String = "",
)

@Serializable
data class TurnMetrics(
    @SerialName("tokens_per_sec") val tokensPerSec: Double = 0.0,
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("input_tokens") val inputTokens: Long = 0L,
    @SerialName("output_tokens") val outputTokens: Long = 0L,
    @SerialName("reasoning_tokens") val reasoningTokens: Long = 0L,
    @SerialName("cached_tokens") val cachedTokens: Long = 0L,
    @SerialName("cache_write_tokens") val cacheWriteTokens: Long = 0L,
    @SerialName("duration_ms") val durationMs: Long = 0L,
    @SerialName("active_stream_ms") val activeStreamMs: Long = 0L,
    @SerialName("ttft_ms") val ttftMs: Long = 0L,
    @SerialName("is_live") val isLive: Boolean = false,
    @SerialName("is_estimated") val isEstimated: Boolean = false,
) {
    val hasDisplayData: Boolean
        get() = totalTokens > 0L || tokensPerSec > 0.0 || durationMs > 0L
}

@Serializable
data class ContextWindowUsage(
    @SerialName("used_tokens") val usedTokens: Long = 0L,
    @SerialName("max_tokens") val maxTokens: Long = 0L,
    val ratio: Double = 0.0,
    val percent: Double = 0.0,
    val level: String = "normal",
    @SerialName("model_id") val modelId: String = "",
    @SerialName("is_estimated") val isEstimated: Boolean = false,
    @SerialName("is_live") val isLive: Boolean = false,
) {
    val isValid: Boolean
        get() = maxTokens > 0L

    val remainingTokens: Long
        get() = if (isValid) (maxTokens - usedTokens).coerceAtLeast(0L) else 0L
}

@Serializable
data class OptimisticMessage(
    @SerialName("client_msg_id") val clientMsgId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val kind: String = ProtocolConstants.OPTIMISTIC_TURN_START,
    val text: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    val annotations: List<InlineAnnotation> = emptyList(),
    @SerialName("created_at") val createdAt: String = "",
    @SerialName("delivery_failed") val deliveryFailed: Boolean = false,
)

@Serializable
data class QuestionOption(
    val id: String = "",
    val label: String = "",
    val description: String = "",
)

@Serializable
data class QuestionPrompt(
    val id: String = "",
    val header: String = "",
    val question: String = "",
    val options: List<QuestionOption> = emptyList(),
    @SerialName("multi_select") val multiSelect: Boolean = false,
    @SerialName("allow_other") val allowOther: Boolean = false,
    val skippable: Boolean = false,
    val multiline: Boolean = false,
    @SerialName("initial_value") val initialValue: String = "",
    val placeholder: String = "",
    @SerialName("is_secret") val isSecret: Boolean = false,
)

@Serializable
data class QuestionAnswer(
    @SerialName("question_id") val questionId: String = "",
    @SerialName("option_ids") val optionIds: List<String> = emptyList(),
    val other: String = "",
)

@Serializable
data class ApprovalRequest(
    @SerialName("approval_id") val approvalId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("turn_id") val turnId: String = "",
    @SerialName("tool_call_id") val toolCallId: String = "",
    val kind: String = ProtocolConstants.APPROVAL_COMMAND,
    val title: String = "",
    val message: String = "",
    val command: String = "",
    val cwd: String = "",
    @SerialName("file_path") val filePath: String = "",
    val patch: String = "",
    @SerialName("reason_code") val reasonCode: String = "",
    val options: List<String> = emptyList(),
    val questions: List<QuestionPrompt> = emptyList(),
    @SerialName("created_at") val createdAt: String = "",
    val boundary: String = "",
    @SerialName("auto_approved") val autoApproved: Boolean = false,
    @SerialName("file_paths") val filePaths: List<String> = emptyList(),
) {
    val isQuestion: Boolean
        get() = kind == ProtocolConstants.APPROVAL_QUESTION ||
            boundary == ProtocolConstants.BOUNDARY_QUESTION ||
            questions.isNotEmpty()
}

@Serializable
data class ApprovalResolution(
    @SerialName("approval_id") val approvalId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val decision: String = "",
    val note: String = "",
    val answers: List<QuestionAnswer> = emptyList(),
    @SerialName("resolved_at") val resolvedAt: String = "",
)

@Serializable
data class SessionErrorPayload(
    val error: RPCError = RPCError(),
    val recoverable: Boolean = false,
)

@Serializable
data class DiffFileStat(
    val path: String = "",
    @SerialName("old_path") val oldPath: String = "",
    val status: String = "M",
    val additions: Int = 0,
    val deletions: Int = 0,
    @SerialName("binary") val binary: Boolean = false,
    @SerialName("size_bytes") val sizeBytes: Long = 0L,
    @SerialName("mime_type") val mimeType: String = "",
    @SerialName("modified_at") val modifiedAt: String = "",
    @SerialName("category") val category: String = "",
    @SerialName("backup_id") val backupId: String = "",
)

@Serializable
data class DiffUpdatedPayload(
    @SerialName("worktree_id") val worktreeId: String = "",
    val patch: String = "",
    val files: List<DiffFileStat> = emptyList(),
    @SerialName("total_additions") val totalAdditions: Int = 0,
    @SerialName("total_deletions") val totalDeletions: Int = 0,
)

@Serializable
data class PlanStep(
    val id: String = "",
    val title: String = "",
    val status: String = "pending",
)

typealias PlanStepDto = PlanStep

@Serializable
data class SlashCommand(
    val name: String = "",
    val description: String = "",
    @SerialName("input_hint") val inputHint: String = "",
    val source: String = "",
)

@Serializable
data class QueuedTurn(
    @SerialName("queue_id") val queueId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val prompt: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    val interrupt: Boolean = false,
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class QueueTurnResult(
    @SerialName("queue_id") val queueId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val position: Int = 0,
)

@Serializable
data class SendTurnResult(
    @SerialName("session_id") val sessionId: String = "",
    val action: String = "",
    @SerialName("turn_id") val turnId: String = "",
    @SerialName("queue_id") val queueId: String = "",
    val position: Int = 0,
    @SerialName("client_msg_id") val clientMsgId: String = "",
)

@Serializable
data class ListWorktreeFilesResult(
    @SerialName("worktree_id") val worktreeId: String = "",
    val files: List<String> = emptyList(),
    val truncated: Boolean = false,
)

@Serializable
data class PeerPolicy(
    val policy: String = ProtocolConstants.PEER_POLICY_AUTO_COLLABORATE,
    val ambient: String = ProtocolConstants.PEER_AMBIENT_DELTA,
    @SerialName("steer_on_conflict") val steerOnConflict: Boolean = true,
    @SerialName("max_hop_depth") val maxHopDepth: Int = 4,
    @SerialName("token_cap") val tokenCap: Int = 400,
    @SerialName("wake_cooldown_sec") val wakeCooldownSec: Int = 5,
)

@Serializable
data class PeerPresence(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("project_id") val projectId: String = "",
    val title: String = "",
    val harness: String = "",
    val model: String = "",
    @SerialName("worktree_id") val worktreeId: String = "",
    val branch: String = "",
    @SerialName("worktree_path") val worktreePath: String = "",
    val status: String = ProtocolConstants.SESSION_IDLE,
    @SerialName("active_tool") val activeTool: String = "",
    @SerialName("current_intent") val currentIntent: String = "",
    @SerialName("touched_files") val touchedFiles: List<String> = emptyList(),
    @SerialName("claimed_paths") val claimedPaths: List<String> = emptyList(),
    @SerialName("last_seq") val lastSeq: Long = 0L,
    @SerialName("updated_at") val updatedAt: String = "",
    val role: String = "",
    val ephemeral: Boolean = false,
)

@Serializable
data class PeerClaim(
    val id: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("path_glob") val pathGlob: String = "",
    val note: String = "",
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class FileOverlap(
    @SerialName("project_id") val projectId: String = "",
    @SerialName("file_path") val filePath: String = "",
    @SerialName("session_ids") val sessionIds: List<String> = emptyList(),
    @SerialName("session_titles") val sessionTitles: List<String> = emptyList(),
    val branches: List<String> = emptyList(),
    @SerialName("same_worktree") val sameWorktree: Boolean = false,
    @SerialName("detected_at") val detectedAt: String = "",
)

@Serializable
data class PeerMessage(
    val id: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("from_session_id") val fromSessionId: String = "",
    @SerialName("from_title") val fromTitle: String = "",
    @SerialName("from_harness") val fromHarness: String = "",
    @SerialName("from_branch") val fromBranch: String = "",
    @SerialName("to_session_id") val toSessionId: String = "",
    @SerialName("to_title") val toTitle: String = "",
    @SerialName("to_harness") val toHarness: String = "",
    @SerialName("to_branch") val toBranch: String = "",
    val kind: String = ProtocolConstants.PEER_MSG_INFO,
    @SerialName("reply_to_id") val replyToId: String = "",
    val body: String = "",
    val artifacts: List<String> = emptyList(),
    @SerialName("hop_depth") val hopDepth: Int = 0,
    @SerialName("delivered_seq") val deliveredSeq: Long = 0L,
    @SerialName("read_at") val readAt: String? = null,
    @SerialName("created_at") val createdAt: String = "",
)

@Serializable
data class PeerListResult(
    @SerialName("project_id") val projectId: String = "",
    val peers: List<PeerPresence> = emptyList(),
    val overlaps: List<FileOverlap> = emptyList(),
    val claims: List<PeerClaim> = emptyList(),
    val policy: PeerPolicy = PeerPolicy(),
)

@Serializable
data class PeerMessagesResult(
    val messages: List<PeerMessage> = emptyList(),
    @SerialName("unread_count") val unreadCount: Int = 0,
)

@Serializable
data class PairedClient(
    val id: String = "",
    @SerialName("client_name") val clientName: String = "",
    @SerialName("client_platform") val clientPlatform: String = "",
    @SerialName("issued_at") val issuedAt: String = "",
    @SerialName("last_seen_at") val lastSeenAt: String = "",
    val revoked: Boolean = false,
)

@Serializable
data class OrderedDiffFile(
    @SerialName("original_idx") val originalIdx: Int = 0,
    val stat: DiffFileStat = DiffFileStat(),
    val importance: String = ProtocolConstants.DIFF_IMPORTANCE_SUPPORTING,
    val reason: String = "",
)

@Serializable
data class ParsedDiffLine(
    val kind: String = ProtocolConstants.DIFF_LINE_CONTEXT,
    @SerialName("old_line") val oldLine: Int = 0,
    @SerialName("new_line") val newLine: Int = 0,
    val text: String = "",
)

@Serializable
data class ParsedDiffHunk(
    val index: Int = 0,
    val header: String = "",
    @SerialName("old_start") val oldStart: Int = 0,
    @SerialName("old_lines") val oldLines: Int = 0,
    @SerialName("new_start") val newStart: Int = 0,
    @SerialName("new_lines") val newLines: Int = 0,
    val lines: List<ParsedDiffLine> = emptyList(),
)

@Serializable
data class ParsedDiffFile(
    @SerialName("old_path") val oldPath: String = "",
    @SerialName("new_path") val newPath: String = "",
    val path: String = "",
    val status: String = "M",
    val headers: List<String> = emptyList(),
    val additions: Int = 0,
    val deletions: Int = 0,
    val hunks: List<ParsedDiffHunk> = emptyList(),
)

// -----------------------------------------------------------------------------
// Layer 1 Shared Presenter & Live Activity DTOs (internal/client/presenter.go)
// -----------------------------------------------------------------------------

@Serializable
data class PeerTurnTriggerDto(
    @SerialName("message_id") val messageId: String = "",
    @SerialName("from_session_id") val fromSessionId: String = "",
    @SerialName("from_title") val fromTitle: String = "",
    @SerialName("from_harness") val fromHarness: String = "",
    @SerialName("from_branch") val fromBranch: String = "",
    val kind: String = "",
    @SerialName("reply_to_id") val replyToId: String = "",
    val body: String = "",
    val artifacts: List<String> = emptyList(),
    @SerialName("hop_depth") val hopDepth: Int = 0,
    val steered: Boolean = false,
    @SerialName("overlap_notice") val overlapNotice: Boolean = false,
)

@Serializable
data class TimelineRenderItemDto(
    val key: String = "",
    val kind: String = "",
    @SerialName("turn_id") val turnId: String = "",
    val harness: String = "",
    val message: TimelineMessage? = null,
    val thoughts: List<ThoughtBlock> = emptyList(),
    @SerialName("tool_calls") val toolCalls: List<ToolCallState> = emptyList(),
    @SerialName("active_tool_calls") val activeToolCalls: List<ToolCallState> = emptyList(),
    @SerialName("completed_tool_calls") val completedToolCalls: List<ToolCallState> = emptyList(),
    @SerialName("pinned_subagents") val pinnedSubagents: List<WorkLogPayload> = emptyList(),
    @SerialName("regular_work_logs") val regularWorkLogs: List<WorkLogPayload> = emptyList(),
    @SerialName("is_streaming") val isStreaming: Boolean = false,
    @SerialName("is_synthetic_placeholder") val isSyntheticPlaceholder: Boolean = false,
    @SerialName("show_diff_summary") val showDiffSummary: Boolean = false,
    @SerialName("diff_files_count") val diffFilesCount: Int = 0,
    @SerialName("diff_additions") val diffAdditions: Int = 0,
    @SerialName("diff_deletions") val diffDeletions: Int = 0,
    @SerialName("stop_reason") val stopReason: String = "",
    @SerialName("turn_metrics") val turnMetrics: TurnMetrics? = null,
    @SerialName("peer_message") val peerMessage: PeerMessage? = null,
    @SerialName("peer_trigger") val peerTrigger: PeerTurnTriggerDto? = null,
    @SerialName("peer_direction") val peerDirection: String = "",
    @SerialName("peer_woke_turn") val peerWokeTurn: Boolean = false,
    @SerialName("peer_steered_turn") val peerSteeredTurn: Boolean = false,
    @SerialName("peer_reply_sender") val peerReplySender: String = "",
    @SerialName("peer_reply_preview") val peerReplyPreview: String = "",
    val optimistic: OptimisticMessage? = null,
    @SerialName("session_error") val sessionError: SessionErrorPayload? = null,
)

@Serializable
data class AttentionEntryDto(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("host_id") val hostId: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("project_name") val projectName: String = "",
    val title: String = "",
    val harness: String = "",
    val status: String = "",
    @SerialName("source_branch") val sourceBranch: String = "",
    @SerialName("reason_kind") val reasonKind: String = "",
    @SerialName("reason_summary") val reasonSummary: String = "",
    @SerialName("risk_boundary") val riskBoundary: String = "",
    @SerialName("unread_approvals") val unreadApprovals: Int = 0,
    @SerialName("overlap_count") val overlapCount: Int = 0,
    val additions: Int = 0,
    val deletions: Int = 0,
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("waiting_since") val waitingSince: String? = null,
    @SerialName("working_since") val workingSince: String? = null,
    @SerialName("last_completed_at") val lastCompletedAt: String? = null,
    val unread: Boolean = false,
    val muted: Boolean = false,
)

@Serializable
data class AttentionBucketsDto(
    @SerialName("needs_you") val needsYou: List<AttentionEntryDto> = emptyList(),
    val working: List<AttentionEntryDto> = emptyList(),
    val ready: List<AttentionEntryDto> = emptyList(),
    val settled: List<AttentionEntryDto> = emptyList(),
)

/**
 * Canonical 5-mode session classification modes shared across desktop & mobile
 * (mirrors Go `client.SidebarGroupMode` in `internal/client/sidebar_group.go`).
 *
 * Host scoping is elevated above grouping as a top-level selector and host-partitioned
 * project layer. [HOST] is kept only as a legacy wire alias for saved preferences and
 * backward compatibility; [fromWireValue] upgrades `"host"` seamlessly to [PROJECTS].
 */
enum class SessionGroupMode(val wireValue: String) {
    PROJECTS(ProtocolConstants.SIDEBAR_GROUP_PROJECTS),
    ATTENTION(ProtocolConstants.SIDEBAR_GROUP_ATTENTION),
    STATUS(ProtocolConstants.SIDEBAR_GROUP_STATUS),
    HOST(ProtocolConstants.SIDEBAR_GROUP_HOST),
    HARNESS(ProtocolConstants.SIDEBAR_GROUP_HARNESS),
    RECENT(ProtocolConstants.SIDEBAR_GROUP_RECENT);

    companion object {
        /**
         * All user-selectable classification modes in canonical display order
         * (mirrors Go `client.AllSidebarGroupModes`).
         */
        val selectableModes: List<SessionGroupMode> = listOf(
            PROJECTS,
            ATTENTION,
            STATUS,
            HARNESS,
            RECENT,
        )

        fun fromWireValue(raw: String?): SessionGroupMode {
            val normalized = raw?.trim()?.lowercase().orEmpty()
            if (normalized == ProtocolConstants.SIDEBAR_GROUP_HOST) {
                return PROJECTS
            }
            return entries.firstOrNull { it.wireValue == normalized } ?: PROJECTS
        }

        fun isValid(raw: String?): Boolean {
            val normalized = raw?.trim()?.lowercase().orEmpty()
            return entries.any { it.wireValue == normalized }
        }
    }
}

/**
 * Thread ordering within sidebar groups and flat lists
 * (mirrors Go `client.SidebarSortOrder` in `internal/client/sidebar_group.go`).
 */
enum class SessionSortOrder(val wireValue: String) {
    UPDATED(ProtocolConstants.SIDEBAR_SORT_UPDATED),
    CREATED(ProtocolConstants.SIDEBAR_SORT_CREATED),
    MANUAL(ProtocolConstants.SIDEBAR_SORT_MANUAL);

    companion object {
        fun fromWireValue(raw: String?): SessionSortOrder {
            val normalized = raw?.trim()?.lowercase().orEmpty()
            return entries.firstOrNull { it.wireValue == normalized } ?: UPDATED
        }

        fun isValid(raw: String?): Boolean {
            val normalized = raw?.trim()?.lowercase().orEmpty()
            return entries.any { it.wireValue == normalized }
        }
    }
}

/**
 * One collapsible or flat group of sessions returned by `Bridge.GroupedSessionsJSON`
 * (mirrors Go `client.SidebarGroup` in `internal/client/sidebar_group.go`).
 */
@Serializable
data class SidebarGroup(
    val key: String = "",
    val kind: String = "",
    val label: String = "",
    val subtitle: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("host_id") val hostId: String = "",
    val harness: String = "",
    @SerialName("session_ids") val sessionIds: List<String> = emptyList(),
    @SerialName("total_count") val totalCount: Int = 0,
)

/**
 * One host option in the top-level sidebar host scope bar and host-partitioned
 * project sections shared across desktop & mobile
 * (mirrors Go `client.SidebarHostScopeEntry` in `internal/client/sidebar_group.go`).
 */
@Serializable
data class SidebarHostScopeEntry(
    @SerialName("host_id") val hostId: String = "",
    val name: String = "",
    val transport: String = "",
    @SerialName("is_local") val isLocal: Boolean = false,
    val connected: Boolean = false,
    @SerialName("project_count") val projectCount: Int = 0,
    @SerialName("session_count") val sessionCount: Int = 0,
)

@Serializable
data class MergeValidationResultDto(
    val valid: Boolean = true,
    @SerialName("error_code") val errorCode: String = "",
    @SerialName("default_title") val defaultTitle: String = "",
)

@Serializable
data class RankedFileCandidateDto(
    val path: String = "",
    val modified: Boolean = false,
    val score: Int = 0,
)

@Serializable
data class LiveActivityRowDto(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("host_name") val hostName: String = "",
    @SerialName("project_name") val projectName: String = "",
    val title: String = "",
    val harness: String = "",
    val phase: String = ProtocolConstants.LIVE_PHASE_RUNNING,
    @SerialName("updated_at_unix_ms") val updatedAtUnixMs: Long = 0L,
)

@Serializable
data class LiveActivitySnapshotDto(
    val active: Boolean = false,
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("host_name") val hostName: String = "",
    @SerialName("project_name") val projectName: String = "",
    val title: String = "",
    val harness: String = "",
    val status: String = ProtocolConstants.LIVE_STATUS_IDLE,
    @SerialName("active_tool") val activeTool: String = "",
    @SerialName("plan_done") val planDone: Int = 0,
    @SerialName("plan_total") val planTotal: Int = 0,
    @SerialName("plan_current_step") val planCurrentStep: String = "",
    @SerialName("pending_approval_count") val pendingApprovalCount: Int = 0,
    @SerialName("top_approval_boundary") val topApprovalBoundary: String = "",
    @SerialName("top_approval_summary") val topApprovalSummary: String = "",
    @SerialName("running_session_count") val runningSessionCount: Int = 0,
    @SerialName("updated_at_unix_ms") val updatedAtUnixMs: Long = 0L,
    val rows: List<LiveActivityRowDto> = emptyList(),
    @SerialName("active_count") val activeCount: Int = 0,
    @SerialName("attention_count") val attentionCount: Int = 0,
    @SerialName("failed_count") val failedCount: Int = 0,
    @SerialName("background_count") val backgroundCount: Int = 0,
    @SerialName("background_kind") val backgroundKind: String = "",
    @SerialName("background_started_at_ms") val backgroundStartedAtMs: Long = 0L,
    @SerialName("primary_phase") val primaryPhase: String = "",
)

@Serializable
data class LiveActivityPayload(
    val snapshot: LiveActivitySnapshotDto = LiveActivitySnapshotDto(),
    @SerialName("theme_id") val themeId: String = "dusk_light",
    val locale: String = "en-US",
)

data class PtyOutputEvent(
    val ptyId: String,
    val data: ByteArray,
) {
    val text: String get() = data.decodeToString()

    override fun equals(other: Any?): Boolean {
        if (this === other) return true
        if (other !is PtyOutputEvent) return false
        return ptyId == other.ptyId && data.contentEquals(other.data)
    }

    override fun hashCode(): Int = 31 * ptyId.hashCode() + data.contentHashCode()
}

data class PtyClosedEvent(
    val ptyId: String,
    val errorMessage: String = "",
)

@Serializable
data class SessionTimeline(
    @SerialName("session_id") val sessionId: String = "",
    val messages: List<TimelineMessage> = emptyList(),
    val thoughts: List<ThoughtBlock> = emptyList(),
    @SerialName("work_log") val workLog: List<WorkLogPayload> = emptyList(),
    @SerialName("tool_calls") val toolCalls: List<ToolCallState> = emptyList(),
    @SerialName("activity_summary") val activitySummary: ActivitySummary? = null,
    val optimistic: List<OptimisticMessage> = emptyList(),
    @Serializable(with = TurnSummaryMapSerializer::class)
    val turns: Map<String, TurnSummary> = emptyMap(),
    @SerialName("last_error") val lastError: SessionErrorPayload? = null,
    @SerialName("peer_messages") val peerMessages: List<PeerMessage> = emptyList(),
    @SerialName("queued_turns") val queuedTurns: List<QueuedTurn> = emptyList(),
    @SerialName("timeline_incomplete") val timelineIncomplete: Boolean = false,
    @SerialName("messages_delta_only") val messagesDeltaOnly: Boolean = false,
    @SerialName("thoughts_delta_only") val thoughtsDeltaOnly: Boolean = false,
    @SerialName("content_appends") val contentAppends: Map<String, String> = emptyMap(),
) {
    fun resolvedActivitySummary(): ActivitySummary =
        ActivitySummaryFallback.resolve(this)
}

@Serializable
data class StateSnapshot(
    val hosts: List<HostState> = emptyList(),
    val projects: List<Project> = emptyList(),
    @Serializable(with = WorktreeListMapSerializer::class)
    val worktrees: Map<String, List<WorktreeInfo>> = emptyMap(),
    @Serializable(with = SessionMapSerializer::class)
    val sessions: Map<String, Session> = emptyMap(),
    @Serializable(with = SessionTimelineMapSerializer::class)
    val timelines: Map<String, SessionTimeline> = emptyMap(),
    @Serializable(with = DiffUpdatedPayloadMapSerializer::class)
    val diffs: Map<String, DiffUpdatedPayload> = emptyMap(),
    @Serializable(with = PlanStepListMapSerializer::class)
    val plans: Map<String, List<PlanStep>> = emptyMap(),
    @Serializable(with = ApprovalListMapSerializer::class)
    val approvals: Map<String, List<ApprovalRequest>> = emptyMap(),
    @Serializable(with = BranchRefListMapSerializer::class)
    val branches: Map<String, List<BranchRef>> = emptyMap(),
    @Serializable(with = StringListMapSerializer::class)
    @SerialName("worktree_files") val worktreeFiles: Map<String, List<String>> = emptyMap(),
    @Serializable(with = SlashCommandListMapSerializer::class)
    @SerialName("session_commands") val sessionCommands: Map<String, List<SlashCommand>> = emptyMap(),
    @Serializable(with = FileOverlapListMapSerializer::class)
    @SerialName("peer_overlaps") val peerOverlaps: Map<String, List<FileOverlap>> = emptyMap(),
    @Serializable(with = PeerPresenceMapSerializer::class)
    @SerialName("peer_presences") val peerPresences: Map<String, PeerPresence> = emptyMap(),
    @Serializable(with = PeerPolicyMapSerializer::class)
    @SerialName("peer_policies") val peerPolicies: Map<String, PeerPolicy> = emptyMap(),
) {
    fun allApprovals(): List<ApprovalRequest> =
        approvals.values
            .flatten()
            .sortedWith(compareBy<ApprovalRequest> { it.createdAt }.thenBy { it.approvalId })

    fun diffForWorktree(worktreeId: String): DiffUpdatedPayload? {
        if (worktreeId.isBlank()) return null
        return diffs[worktreeId] ?: diffs.values.firstOrNull { it.worktreeId == worktreeId }
    }

    fun overlapsForSession(sessionId: String): List<FileOverlap> {
        val sid = sessionId.trim()
        if (sid.isEmpty() || peerOverlaps.isEmpty()) return emptyList()
        val projectId = sessions[sid]?.projectId?.trim().orEmpty()
            .ifBlank { peerPresences[sid]?.projectId?.trim().orEmpty() }
        val candidates = if (projectId.isNotBlank()) {
            peerOverlaps[projectId].orEmpty()
        } else {
            peerOverlaps.values.flatten()
        }
        return candidates
            .filter { sid in it.sessionIds }
            .sortedWith(compareBy<FileOverlap> { it.filePath }.thenBy { it.detectedAt })
    }

    fun peerPolicyForProject(hostId: String, projectId: String): PeerPolicy? {
        val pid = projectId.trim()
        if (pid.isNotEmpty()) {
            peerPolicies[pid]?.let { return it }
        }
        val hid = hostId.trim()
        if (hid.isNotEmpty()) {
            peerPolicies[hid]?.let { return it }
        }
        return null
    }
}

@Serializable
data class EventEnvelope(
    val seq: Long = 0L,
    @SerialName("session_seq") val sessionSeq: Long = 0L,
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("turn_id") val turnId: String = "",
    val timestamp: String = "",
    val type: String = "",
    val payload: JsonElement = JsonObject(emptyMap()),
)

@Serializable
data class TurnStartedPayload(
    @SerialName("turn_id") val turnId: String = "",
    val prompt: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    @SerialName("client_msg_id") val clientMsgId: String = "",
    val harness: String = "",
)

@Serializable
data class TurnQueuedPayload(
    @SerialName("queue_id") val queueId: String = "",
    @SerialName("session_id") val sessionId: String = "",
    val prompt: String = "",
    val attachments: List<ContextAttachment> = emptyList(),
    @SerialName("client_msg_id") val clientMsgId: String = "",
    val interrupt: Boolean = false,
    val action: String = "",
    val position: Int = 0,
)

@Serializable
data class TurnCompletedPayload(
    @SerialName("turn_id") val turnId: String = "",
    @SerialName("stop_reason") val stopReason: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    val harness: String = "",
    val model: String = "",
    val usage: TokenUsage? = null,
)

// -----------------------------------------------------------------------------
// Local Skein Usage Statistics DTOs (pkg/protocol/usage.go)
// -----------------------------------------------------------------------------

@Serializable
data class UsageSummaryParams(
    val range: String = ProtocolConstants.USAGE_RANGE_30D,
    val harness: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("tz_offset_minutes") val tzOffsetMinutes: Int = 0,
    @SerialName("refresh_pricing") val refreshPricing: Boolean = false,
)

@Serializable
data class UsageTotals(
    val turns: Long = 0L,
    val sessions: Long = 0L,
    @SerialName("input_tokens") val inputTokens: Long = 0L,
    @SerialName("output_tokens") val outputTokens: Long = 0L,
    @SerialName("reasoning_tokens") val reasoningTokens: Long = 0L,
    @SerialName("cached_tokens") val cachedTokens: Long = 0L,
    @SerialName("cache_write_tokens") val cacheWriteTokens: Long = 0L,
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("cost_usd") val costUsd: Double = 0.0,
    @SerialName("reported_cost_usd") val reportedCostUsd: Double = 0.0,
    @SerialName("estimated_cost_usd") val estimatedCostUsd: Double = 0.0,
    @SerialName("unpriced_turns") val unpricedTurns: Long = 0L,
    @SerialName("cache_hit_rate") val cacheHitRate: Double = 0.0,
)

@Serializable
data class UsageModelBreakdown(
    val model: String = "",
    @SerialName("display_name") val displayName: String = "",
    val provider: String = "",
    val brand: String = "",
    val harness: String = "",
    val turns: Long = 0L,
    val sessions: Long = 0L,
    @SerialName("input_tokens") val inputTokens: Long = 0L,
    @SerialName("output_tokens") val outputTokens: Long = 0L,
    @SerialName("reasoning_tokens") val reasoningTokens: Long = 0L,
    @SerialName("cached_tokens") val cachedTokens: Long = 0L,
    @SerialName("cache_write_tokens") val cacheWriteTokens: Long = 0L,
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("cost_usd") val costUsd: Double = 0.0,
    @SerialName("cost_source") val costSource: String = "",
    @SerialName("input_price_per_mtok") val inputPricePerMtok: Double = 0.0,
    @SerialName("output_price_per_mtok") val outputPricePerMtok: Double = 0.0,
    @SerialName("cache_read_price_per_mtok") val cacheReadPricePerMtok: Double = 0.0,
    @SerialName("cache_write_price_per_mtok") val cacheWritePricePerMtok: Double = 0.0,
    @SerialName("pricing_source") val pricingSource: String = "",
    @SerialName("token_share") val tokenShare: Double = 0.0,
    @SerialName("cost_share") val costShare: Double = 0.0,
    @SerialName("last_used_at") val lastUsedAt: String = "",
)

@Serializable
data class UsageHarnessBreakdown(
    val harness: String = "",
    val brand: String = "",
    val turns: Long = 0L,
    val sessions: Long = 0L,
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("cost_usd") val costUsd: Double = 0.0,
    @SerialName("token_share") val tokenShare: Double = 0.0,
    @SerialName("cost_share") val costShare: Double = 0.0,
)

@Serializable
data class UsageProjectBreakdown(
    @SerialName("project_id") val projectId: String = "",
    @SerialName("project_name") val projectName: String = "",
    val turns: Long = 0L,
    val sessions: Long = 0L,
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("cost_usd") val costUsd: Double = 0.0,
    @SerialName("token_share") val tokenShare: Double = 0.0,
)

@Serializable
data class UsageDailyPoint(
    val date: String = "",
    val turns: Long = 0L,
    @SerialName("input_tokens") val inputTokens: Long = 0L,
    @SerialName("output_tokens") val outputTokens: Long = 0L,
    @SerialName("cached_tokens") val cachedTokens: Long = 0L,
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("cost_usd") val costUsd: Double = 0.0,
)

@Serializable
data class UsageRecentSession(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("host_id") val hostId: String = "",
    val title: String = "",
    @SerialName("project_id") val projectId: String = "",
    @SerialName("project_name") val projectName: String = "",
    val harness: String = "",
    val model: String = "",
    val brand: String = "",
    val turns: Long = 0L,
    @SerialName("total_tokens") val totalTokens: Long = 0L,
    @SerialName("cost_usd") val costUsd: Double = 0.0,
    @SerialName("cost_source") val costSource: String = "",
    @SerialName("last_used_at") val lastUsedAt: String = "",
)

@Serializable
data class UsageSummaryResult(
    @SerialName("host_id") val hostId: String = "",
    val range: String = ProtocolConstants.USAGE_RANGE_30D,
    val from: String? = null,
    val to: String = "",
    val totals: UsageTotals = UsageTotals(),
    @SerialName("by_model") val byModel: List<UsageModelBreakdown> = emptyList(),
    @SerialName("by_harness") val byHarness: List<UsageHarnessBreakdown> = emptyList(),
    @SerialName("by_project") val byProject: List<UsageProjectBreakdown> = emptyList(),
    val daily: List<UsageDailyPoint> = emptyList(),
    @SerialName("recent_sessions") val recentSessions: List<UsageRecentSession> = emptyList(),
    @SerialName("pricing_source") val pricingSource: String = "",
    @SerialName("pricing_synced_at") val pricingSyncedAt: String? = null,
    @SerialName("generated_at") val generatedAt: String = "",
)

// -----------------------------------------------------------------------------
// Subscription Quota DTOs & Layer 1 Merge Helpers (pkg/protocol/quota.go + internal/client/quota.go)
// -----------------------------------------------------------------------------

@Serializable
data class UsageQuotasParams(
    val harness: String = "",
    @SerialName("force_refresh") val forceRefresh: Boolean = false,
)

@Serializable
data class UsageQuotaWindow(
    val id: String = "",
    val group: String = "",
    @SerialName("group_description") val groupDescription: String = "",
    val label: String = "",
    @SerialName("window_kind") val windowKind: String = "",
    @SerialName("duration_minutes") val durationMinutes: Long = 0L,
    @SerialName("used_percent") val usedPercent: Double = 0.0,
    @SerialName("remaining_percent") val remainingPercent: Double = 0.0,
    @SerialName("has_percent") val hasPercent: Boolean = false,
    val unlimited: Boolean = false,
    @SerialName("amount_used") val amountUsed: Double? = null,
    @SerialName("amount_limit") val amountLimit: Double? = null,
    @SerialName("amount_remaining") val amountRemaining: Double? = null,
    val unit: String = "",
    @SerialName("display_text") val displayText: String = "",
    @SerialName("resets_at") val resetsAt: String? = null,
    @SerialName("not_read_since") val notReadSince: String? = null,
    val status: String = "",
    val note: String = "",
)

@Serializable
data class UsageQuotaEntry(
    val id: String = "",
    @SerialName("host_id") val hostId: String = "",
    @SerialName("host_name") val hostName: String = "",
    val harness: String = "",
    val provider: String = "",
    @SerialName("display_name") val displayName: String = "",
    val brand: String = "",
    @SerialName("account_label") val accountLabel: String = "",
    val plan: String = "",
    val status: String = "",
    val refreshing: Boolean = false,
    val source: String = "",
    val windows: List<UsageQuotaWindow> = emptyList(),
    @SerialName("credits_balance") val creditsBalance: String = "",
    @SerialName("credits_unlimited") val creditsUnlimited: Boolean = false,
    @SerialName("reset_credits_available") val resetCreditsAvailable: Long = 0L,
    val note: String = "",
    val error: String = "",
    @SerialName("read_error") val readError: String = "",
    @SerialName("fetched_at") val fetchedAt: String? = null,
    val stale: Boolean = false,
)

@Serializable
data class UsageQuotasResult(
    @SerialName("host_id") val hostId: String = "",
    val entries: List<UsageQuotaEntry> = emptyList(),
    val refreshing: Boolean = false,
    @SerialName("generated_at") val generatedAt: String = "",
)

internal fun quotaHarnessOrder(kind: String): Int =
    HarnessRegistry.quotaOrder(kind)

internal fun sortUsageQuotaEntries(entries: List<UsageQuotaEntry>): List<UsageQuotaEntry> =
    entries.sortedWith(
        compareBy<UsageQuotaEntry> { quotaHarnessOrder(it.harness) }
            .thenBy { it.harness }
            .thenBy { it.hostName.trim().lowercase() }
            .thenBy { it.hostName }
            .thenBy { it.hostId }
            .thenBy { it.displayName.trim().lowercase() }
            .thenBy { it.displayName }
            .thenBy { it.id },
    )

/**
 * Deterministically merges one or more per-host [UsageQuotasResult] snapshots
 * matching Go `internal/client/quota.go` (`MergeUsageQuotas`).
 */
fun mergeUsageQuotas(
    results: List<UsageQuotasResult>,
    generatedAt: String = "",
): UsageQuotasResult {
    if (results.isEmpty()) {
        return UsageQuotasResult(generatedAt = generatedAt)
    }
    val singleHostId = if (results.size == 1) results[0].hostId.trim() else ""
    var anyRefreshing = false
    val mergedEntries = ArrayList<UsageQuotaEntry>()
    var latestGeneratedAt = generatedAt
    for (r in results) {
        val rHostId = r.hostId.trim()
        if (r.refreshing) {
            anyRefreshing = true
        }
        if (generatedAt.isBlank() && r.generatedAt > latestGeneratedAt) {
            latestGeneratedAt = r.generatedAt
        }
        for (e in r.entries) {
            val resolvedHostId = e.hostId.trim().ifEmpty { rHostId }
            val resolvedBrand = e.brand.trim().ifEmpty {
                HarnessRegistry.brandId(e.harness).ifEmpty { HarnessRegistry.normalizeKind(e.harness) }
            }
            if (e.refreshing) {
                anyRefreshing = true
            }
            mergedEntries += e.copy(
                hostId = resolvedHostId,
                brand = resolvedBrand,
            )
        }
    }
    return UsageQuotasResult(
        hostId = singleHostId,
        entries = sortUsageQuotaEntries(mergedEntries),
        refreshing = anyRefreshing,
        generatedAt = latestGeneratedAt,
    )
}

@Serializable
data class ThoughtDeltaPayload(
    @SerialName("thought_id") val thoughtId: String = "",
    val delta: String = "",
    @SerialName("duration_ms") val durationMs: Long = 0L,
    val completed: Boolean = false,
)

@Serializable
data class AuthHandshakeRequest(
    val token: String = "",
    @SerialName("client_name") val clientName: String = "",
    @SerialName("client_version") val clientVersion: String = "",
    @SerialName("schema_version") val schemaVersion: String = ProtocolConstants.SCHEMA_VERSION,
    @SerialName("after_seq") val afterSeq: Long = 0L,
)

@Serializable
data class AuthHandshakeResponse(
    @SerialName("host_id") val hostId: String = "",
    @SerialName("host_name") val hostName: String = "",
    @SerialName("daemon_version") val daemonVersion: String = "",
    @SerialName("schema_version") val schemaVersion: String = ProtocolConstants.SCHEMA_VERSION,
    @SerialName("current_seq") val currentSeq: Long = 0L,
    val harnesses: List<HarnessInfo> = emptyList(),
    @SerialName("zero_telemetry") val zeroTelemetry: Boolean = true,
)

@Serializable
data class RPCRequestFrame(
    val jsonrpc: String = ProtocolConstants.JSON_RPC_VERSION,
    val id: JsonElement? = null,
    val method: String = "",
    val params: JsonElement? = null,
)

@Serializable
data class RPCResponseFrame(
    val jsonrpc: String = ProtocolConstants.JSON_RPC_VERSION,
    val id: JsonElement? = null,
    val result: JsonElement? = null,
    val error: RPCError? = null,
)

@Serializable
data class HandshakeFixtureEnvelope(
    val request: RPCRequestFrame,
    val response: RPCResponseFrame,
)

// -----------------------------------------------------------------------------
// Office / Spreadsheet / Document Workspace DTOs (pkg/protocol/methods.go & office.go)
// -----------------------------------------------------------------------------

@Serializable
data class ArtifactInfo(
    val path: String = "",
    val name: String = "",
    val category: String = ProtocolConstants.ARTIFACT_CATEGORY_OTHER,
    @SerialName("mime_type") val mimeType: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0L,
    val binary: Boolean = false,
    @SerialName("modified_at") val modifiedAt: String = "",
    val status: String = "",
    @SerialName("has_backup") val hasBackup: Boolean = false,
    @SerialName("latest_backup_id") val latestBackupId: String = "",
    val previewable: Boolean = false,
)

@Serializable
data class WorkspaceArtifactsResult(
    @SerialName("project_id") val projectId: String = "",
    @SerialName("worktree_id") val worktreeId: String = "",
    @SerialName("root_path") val rootPath: String = "",
    val artifacts: List<ArtifactInfo> = emptyList(),
    val truncated: Boolean = false,
)

@Serializable
data class WorkspaceReadFileResult(
    val path: String = "",
    val name: String = "",
    @SerialName("mime_type") val mimeType: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0L,
    val offset: Long = 0L,
    @SerialName("bytes_read") val bytesRead: Int = 0,
    @SerialName("data_base64") val dataBase64: String = "",
    val eof: Boolean = false,
    val sha256: String = "",
)

@Serializable
data class WorkspaceTablePreview(
    val path: String = "",
    val format: String = "",
    val sheets: List<String> = emptyList(),
    @SerialName("active_sheet") val activeSheet: String = "",
    @SerialName("total_rows") val totalRows: Int = 0,
    @SerialName("total_cols") val totalCols: Int = 0,
    @SerialName("offset_row") val offsetRow: Int = 0,
    val headers: List<String> = emptyList(),
    @Serializable(with = NonNullStringMatrixSerializer::class)
    val rows: List<List<String>> = emptyList(),
    @SerialName("text_preview") val textPreview: String = "",
    val truncated: Boolean = false,
)

@Serializable
data class WorkspaceStageAttachmentResult(
    val path: String = "",
    @SerialName("relative_path") val relativePath: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0L,
    @SerialName("mime_type") val mimeType: String = "",
    val category: String = ProtocolConstants.ARTIFACT_CATEGORY_OTHER,
    val summary: String = "",
)

@Serializable
data class WorkspaceBackupEntry(
    val id: String = "",
    @SerialName("original_path") val originalPath: String = "",
    @SerialName("backup_path") val backupPath: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0L,
    @SerialName("created_at") val createdAt: String = "",
    val reason: String = "",
)

@Serializable
data class WorkspaceBackupsResult(
    val backups: List<WorkspaceBackupEntry> = emptyList(),
)

@Serializable
data class WorkspaceRestoreBackupResult(
    @SerialName("restored_path") val restoredPath: String = "",
    @SerialName("backup_id") val backupId: String = "",
)

@Serializable
data class OfficeToolStatus(
    val name: String = "",
    val kind: String = "",
    val available: Boolean = false,
    val version: String = "",
    @SerialName("binary_path") val binaryPath: String = "",
    @SerialName("install_hint") val installHint: String = "",
)

@Serializable
data class OfficeToolchainReport(
    @SerialName("checked_at") val checkedAt: String = "",
    @SerialName("python_available") val pythonAvailable: Boolean = false,
    @SerialName("python_binary") val pythonBinary: String = "",
    @SerialName("python_version") val pythonVersion: String = "",
    val tools: List<OfficeToolStatus> = emptyList(),
)

@Serializable
data class MarkdownTableDto(
    val index: Int = 0,
    val headers: List<String> = emptyList(),
    val alignments: List<String> = emptyList(),
    @Serializable(with = NonNullStringMatrixSerializer::class)
    val rows: List<List<String>> = emptyList(),
)

@Serializable
data class OutlineHeadingDto(
    val level: Int = 1,
    val title: String = "",
    val slug: String = "",
    val line: Int = 0,
)

// -----------------------------------------------------------------------------
// App Self-Update DTOs & Pure Comparison Helpers (pkg/protocol/update.go)
// -----------------------------------------------------------------------------

@Serializable
data class AppUpdateRelease(
    val target: String = "",
    val channel: String = "",
    @SerialName("release_id") val releaseId: String = "",
    @SerialName("version_name") val versionName: String = "",
    @SerialName("version_code") val versionCode: Long = 0L,
    @SerialName("min_android_sdk") val minAndroidSdk: Int = 0,
    @SerialName("file_name") val fileName: String = "",
    @SerialName("size_bytes") val sizeBytes: Long = 0L,
    val sha256: String = "",
    @SerialName("signing_cert_sha256") val signingCertSha256: String = "",
    @SerialName("git_commit") val gitCommit: String = "",
    @SerialName("built_at") val builtAt: String = "",
    val notes: String = "",
    val source: String = "",
    @SerialName("external_url") val externalUrl: String = "",
)

@Serializable
data class AppUpdateCheckResult(
    @SerialName("host_id") val hostId: String = "",
    @SerialName("host_name") val hostName: String = "",
    val source: String = "",
    val available: Boolean = false,
    val release: AppUpdateRelease? = null,
    val releases: List<AppUpdateRelease> = emptyList(),
    @SerialName("updates_dir") val updatesDir: String = "",
    @SerialName("updates_url") val updatesUrl: String = "",
    @SerialName("checked_at") val checkedAt: String = "",
)

@Serializable
data class AppUpdateDownloadState(
    @SerialName("host_id") val hostId: String = "",
    val target: String = "",
    @SerialName("release_id") val releaseId: String = "",
    @SerialName("version_name") val versionName: String = "",
    @SerialName("version_code") val versionCode: Long = 0L,
    val phase: String = ProtocolConstants.UPDATE_PHASE_IDLE,
    @SerialName("downloaded_bytes") val downloadedBytes: Long = 0L,
    @SerialName("total_bytes") val totalBytes: Long = 0L,
    @SerialName("local_path") val localPath: String = "",
    val sha256: String = "",
    @SerialName("error_code") val errorCode: String = "",
    @SerialName("error_message") val errorMessage: String = "",
    @SerialName("updated_at") val updatedAt: String = "",
)

/**
 * Strips an optional `sha256:` prefix and `:` / `-` / space separators,
 * returning a canonical 64-character lowercase hexadecimal digest or `""` if invalid.
 * Mirrors `pkg/protocol.NormalizeSHA256Hex`.
 */
fun normalizeSha256Hex(raw: String): String {
    var s = raw.trim()
    if (s.length >= 7 && s.substring(0, 7).equals("sha256:", ignoreCase = true)) {
        s = s.substring(7)
    }
    val out = StringBuilder(64)
    for (ch in s) {
        if (ch == ':' || ch == ' ' || ch == '-') continue
        val lower = if (ch in 'A'..'F') (ch.code - 'A'.code + 'a'.code).toChar() else ch
        if ((lower in '0'..'9') || (lower in 'a'..'f')) {
            out.append(lower)
        } else {
            return ""
        }
    }
    return if (out.length == 64) out.toString() else ""
}

/**
 * Reports whether [release] is strictly newer than the installed
 * ([currentVersionCode], [currentVersionName]) pair.
 * Mirrors `pkg/protocol.IsNewerAppUpdate`.
 */
fun isNewerAppUpdate(
    currentVersionCode: Long,
    currentVersionName: String,
    release: AppUpdateRelease,
): Boolean {
    if (release.releaseId.trim().isEmpty()) {
        return false
    }
    if (release.versionCode > 0L && currentVersionCode > 0L) {
        return release.versionCode > currentVersionCode
    }
    return compareAppSemverStrings(release.versionName, currentVersionName) > 0
}

internal fun compareAppSemverStrings(a: String, b: String): Int {
    val pa = parseAppSemverTuple(a)
    val pb = parseAppSemverTuple(b)
    for (i in 0 until 3) {
        if (pa[i] != pb[i]) {
            return if (pa[i] > pb[i]) 1 else -1
        }
    }
    return 0
}

private fun parseAppSemverTuple(raw: String): IntArray {
    var s = raw.trim()
    if (s.startsWith("v")) s = s.substring(1)
    if (s.startsWith("V")) s = s.substring(1)
    val metaIdx = s.indexOfAny(charArrayOf('+', '-'))
    if (metaIdx >= 0) {
        s = s.substring(0, metaIdx)
    }
    val out = IntArray(3)
    val parts = s.split('.')
    val limit = minOf(parts.size, 3)
    for (i in 0 until limit) {
        val n = parts[i].trim().toIntOrNull()
        if (n != null && n > 0) {
            out[i] = n
        }
    }
    return out
}

// -----------------------------------------------------------------------------
// Remote Push Device Registration & Status DTOs (pkg/protocol/push.go)
// -----------------------------------------------------------------------------

@Serializable
data class PushPreferencesDto(
    val enabled: Boolean = true,
    @SerialName("on_approval") val onApproval: Boolean = true,
    @SerialName("on_input") val onInput: Boolean = true,
    @SerialName("on_done") val onDone: Boolean = true,
    @SerialName("on_error") val onError: Boolean = true,
    @SerialName("on_peer_alert") val onPeerAlert: Boolean = true,
    @SerialName("live_activity_enabled") val liveActivityEnabled: Boolean = true,
)

@Serializable
data class RegisterPushDeviceParamsDto(
    @SerialName("device_id") val deviceId: String = "",
    val platform: String = "",
    val token: String = "",
    @SerialName("live_activity_token") val liveActivityToken: String = "",
    @SerialName("live_activity_start_token") val liveActivityStartToken: String = "",
    val environment: String = ProtocolConstants.PUSH_ENV_PRODUCTION,
    val topic: String = "",
    val locale: String = "",
    val prefs: PushPreferencesDto? = null,
)

@Serializable
data class PushDeviceRecordDto(
    @SerialName("device_id") val deviceId: String = "",
    @SerialName("paired_client_id") val pairedClientId: String = "",
    val platform: String = "",
    val environment: String = "",
    val topic: String = "",
    val locale: String = "",
    val prefs: PushPreferencesDto = PushPreferencesDto(),
    @SerialName("has_alert_token") val hasAlertToken: Boolean = false,
    @SerialName("has_live_activity_token") val hasLiveActivityToken: Boolean = false,
    @SerialName("has_live_activity_start_token") val hasLiveActivityStartToken: Boolean = false,
    @SerialName("updated_at") val updatedAt: String = "",
    @SerialName("last_push_at") val lastPushAt: String = "",
    @SerialName("last_error") val lastError: String = "",
)

@Serializable
data class PushStatusResultDto(
    @SerialName("relay_connected") val relayConnected: Boolean = false,
    @SerialName("push_supported") val pushSupported: Boolean = false,
    @SerialName("direct_apns_configured") val directApnsConfigured: Boolean = false,
    @SerialName("direct_apns_error") val directApnsError: String = "",
    @SerialName("push_transport") val pushTransport: String = "",
    @SerialName("registered_devices") val registeredDevices: Int = 0,
    @SerialName("unsupported_reason") val unsupportedReason: String = "",
    val devices: List<PushDeviceRecordDto> = emptyList(),
)

// -----------------------------------------------------------------------------
// Project Directory Browser DTOs (pkg/protocol/project_browse.go)
// -----------------------------------------------------------------------------

@Serializable
data class BrowseProjectDirsParams(
    val path: String = "",
    @SerialName("include_hidden") val includeHidden: Boolean = false,
    val query: String = "",
    val limit: Int = 300,
)

@Serializable
data class ProjectBrowseRoot(
    val label: String = "",
    val path: String = "",
    val kind: String = "",
)

@Serializable
data class ProjectDirEntry(
    val name: String = "",
    val path: String = "",
    @SerialName("is_git") val isGit: Boolean = false,
    @SerialName("is_hidden") val isHidden: Boolean = false,
)

@Serializable
data class BrowseProjectDirsResult(
    val path: String = "",
    @SerialName("parent_path") val parentPath: String = "",
    @SerialName("path_sep") val pathSep: String = "/",
    @SerialName("home_path") val homePath: String = "",
    val roots: List<ProjectBrowseRoot> = emptyList(),
    val entries: List<ProjectDirEntry> = emptyList(),
    val truncated: Boolean = false,
)

// -----------------------------------------------------------------------------
// Null-Tolerant Collection Serializers for Go nil-slice / nil-pointer Maps
// -----------------------------------------------------------------------------

abstract class NonNullListMapSerializer<T : Any>(
    elementSerializer: KSerializer<T>,
) : KSerializer<Map<String, List<T>>> {
    private val cleanSerializer = MapSerializer(String.serializer(), ListSerializer(elementSerializer))
    private val nullableSerializer = MapSerializer(
        String.serializer(),
        ListSerializer(elementSerializer.nullable).nullable,
    ).nullable

    override val descriptor: SerialDescriptor = cleanSerializer.descriptor

    override fun serialize(encoder: Encoder, value: Map<String, List<T>>) {
        cleanSerializer.serialize(encoder, value)
    }

    override fun deserialize(decoder: Decoder): Map<String, List<T>> {
        val raw = nullableSerializer.deserialize(decoder) ?: return emptyMap()
        return buildMap(raw.size) {
            for ((k, v) in raw) {
                put(k, v?.filterNotNull() ?: emptyList())
            }
        }
    }
}

abstract class NonNullValueMapSerializer<V : Any>(
    valueSerializer: KSerializer<V>,
) : KSerializer<Map<String, V>> {
    private val cleanSerializer = MapSerializer(String.serializer(), valueSerializer)
    private val nullableSerializer = MapSerializer(String.serializer(), valueSerializer.nullable).nullable

    override val descriptor: SerialDescriptor = cleanSerializer.descriptor

    override fun serialize(encoder: Encoder, value: Map<String, V>) {
        cleanSerializer.serialize(encoder, value)
    }

    override fun deserialize(decoder: Decoder): Map<String, V> {
        val raw = nullableSerializer.deserialize(decoder) ?: return emptyMap()
        return buildMap(raw.size) {
            for ((k, v) in raw) {
                if (v != null) put(k, v)
            }
        }
    }
}

object NonNullStringMatrixSerializer : KSerializer<List<List<String>>> {
    private val cleanSerializer = ListSerializer(ListSerializer(String.serializer()))
    private val nullableSerializer = ListSerializer(
        ListSerializer(String.serializer().nullable).nullable,
    ).nullable

    override val descriptor: SerialDescriptor = cleanSerializer.descriptor

    override fun serialize(encoder: Encoder, value: List<List<String>>) {
        cleanSerializer.serialize(encoder, value)
    }

    override fun deserialize(decoder: Decoder): List<List<String>> {
        val raw = nullableSerializer.deserialize(decoder) ?: return emptyList()
        return raw.map { row -> row?.map { cell -> cell.orEmpty() } ?: emptyList() }
    }
}

object WorktreeListMapSerializer : NonNullListMapSerializer<WorktreeInfo>(WorktreeInfo.serializer())
object PlanStepListMapSerializer : NonNullListMapSerializer<PlanStep>(PlanStep.serializer())
object ApprovalListMapSerializer : NonNullListMapSerializer<ApprovalRequest>(ApprovalRequest.serializer())
object BranchRefListMapSerializer : NonNullListMapSerializer<BranchRef>(BranchRef.serializer())
object StringListMapSerializer : NonNullListMapSerializer<String>(String.serializer())
object SlashCommandListMapSerializer : NonNullListMapSerializer<SlashCommand>(SlashCommand.serializer())
object FileOverlapListMapSerializer : NonNullListMapSerializer<FileOverlap>(FileOverlap.serializer())

object SessionMapSerializer : NonNullValueMapSerializer<Session>(Session.serializer())
object SessionTimelineMapSerializer : NonNullValueMapSerializer<SessionTimeline>(SessionTimeline.serializer())
object DiffUpdatedPayloadMapSerializer : NonNullValueMapSerializer<DiffUpdatedPayload>(DiffUpdatedPayload.serializer())
object PeerPresenceMapSerializer : NonNullValueMapSerializer<PeerPresence>(PeerPresence.serializer())
object PeerPolicyMapSerializer : NonNullValueMapSerializer<PeerPolicy>(PeerPolicy.serializer())
object TurnSummaryMapSerializer : NonNullValueMapSerializer<TurnSummary>(TurnSummary.serializer())
