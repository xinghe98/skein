#!/usr/bin/env bash
# Production one-click installer, upgrader, and lifecycle manager for skeind on Linux.
# Supports systemd (user or system scope) as well as --no-systemd foreground mode.
# Zero telemetry, zero CGo, secret-safe (0600 env file, never passed in ExecStart).

set -euo pipefail

SCRIPT_NAME="$(basename "${BASH_SOURCE[0]}")"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Defaults
ACTION="install"          # install | upgrade | status | uninstall
SOURCE_MODE="auto"        # auto | binary | url | source
LOCAL_BINARY=""
DOWNLOAD_URL=""
DOWNLOAD_SHA256=""
SOURCE_DIR=""

MODE="ssh"                # ssh | wss | relay | hybrid
LISTEN_ADDR="127.0.0.1:49100"
LISTEN_EXPLICIT=0
WSS_LISTEN=""
WSS_PUBLIC_URL=""
RELAY_URL=""
RELAY_KEY=""
RELAY_KEY_FILE=""
RELAY_KEY_EXPLICIT=0

SCOPE="auto"              # auto | user | system
SERVICE_USER=""
SKEIN_HOME_ARG=""
BIN_DIR_ARG=""
UPDATES_DIR=""
UPDATES_DIR_EXPLICIT=0
DISABLE_ONLINE_PRICING=0
DISABLE_ONLINE_PRICING_EXPLICIT=0
NO_SYSTEMD=0
KEEP_CONFIG=0
RUN_PAIR=0
PURGE=0

# Resolved runtime state
INHERITED_SKEIN_HOME="${SKEIN_HOME:-}"
ARCH=""
TARGET_USER=""
TARGET_GROUP=""
TARGET_USER_HOME=""
SKEIN_HOME=""
BIN_DIR=""
BIN_PATH=""
ENV_FILE=""
CONFIG_FILE=""
UNIT_PATH=""
TMP_DIR=""

log_info()  { printf '[skeind] %s\n' "$*"; }
log_warn()  { printf '[skeind] WARN: %s\n' "$*" >&2; }
log_err()   { printf '[skeind] ERROR: %s\n' "$*" >&2; }
die()       { log_err "$*"; exit 1; }

cleanup() {
  if [[ -n "${TMP_DIR:-}" && -d "$TMP_DIR" ]]; then
    rm -rf -- "$TMP_DIR"
  fi
}
trap cleanup EXIT INT TERM

usage() {
  cat <<EOF
Usage: ${SCRIPT_NAME} [OPTIONS]

Install, upgrade, inspect, or uninstall the headless skeind server on Linux (amd64/arm64).

Binary acquisition (mutually exclusive; defaults to --from-source inside a skein checkout):
  --binary <path>             Install a prebuilt local static skeind binary
  --url <url>                 Download skeind binary from URL (via curl or wget)
  --sha256 <hex>              Expected SHA-256 checksum for --url download
  --from-source [dir]         Build static binary from Go source (CGO_ENABLED=0)

Network / transport modes:
  --mode <mode>               ssh (default) | wss | relay | hybrid
  --listen <addr>             Loopback listen address (default: 127.0.0.1:49100)
  --wss-listen <addr>         TLS 1.3 WSS listen address (default: 0.0.0.0:49280 in wss/hybrid)
  --wss-public-url <url>      Advertised wss:// URL for QR pairing (e.g. wss://host:49280/ws)
  --relay-url <url>           E2EE blind-forwarding relay URL (required for relay/hybrid)
  --relay-key <key>           Relay key / JWT (stored only in 0600 skeind.env)
  --relay-key-file <path>     Read relay key from a local file (recommended over --relay-key)

Service & directory options:
  --scope <scope>             auto (default) | user | system
  --service-user <user>       System service account (system scope; defaults to SUDO_USER or 'skein')
  --home <dir>                Skein home/state directory (default: ~/.skein for user / service user)
  --bin-dir <dir>             Binary install directory (default: ~/.local/bin or /usr/local/bin)
  --updates-dir <dir>         Self-hosted app updates directory (written to skeind.env)
  --disable-online-pricing    Set SKEIN_DISABLE_ONLINE_PRICING=1 in skeind.env
  --no-systemd                Install binary and config without configuring systemd
  --keep-config               Do not overwrite an existing config.toml
  --pair                      Invoke 'skeind pair invite' after healthy startup

Lifecycle actions:
  --upgrade                   Update binary, keep config.toml, restart service, verify health
  --status                    Show systemd unit state, daemon.json, and live /healthz status
  --uninstall                 Stop/disable service and remove unit + binary (preserves --home)
  --purge                     Used with --uninstall to also delete the --home directory
  -h, --help                  Show this help text

Environment variables:
  SKEIN_DEPLOY_RELAY_KEY      Alternative to --relay-key so secrets stay out of process argv
EOF
}

parse_args() {
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --binary)
        [[ $# -ge 2 ]] || die "--binary requires a path"
        SOURCE_MODE="binary"
        LOCAL_BINARY="$2"
        shift 2
        ;;
      --url)
        [[ $# -ge 2 ]] || die "--url requires a URL"
        SOURCE_MODE="url"
        DOWNLOAD_URL="$2"
        shift 2
        ;;
      --sha256)
        [[ $# -ge 2 ]] || die "--sha256 requires a hex digest"
        DOWNLOAD_SHA256="$2"
        shift 2
        ;;
      --from-source)
        SOURCE_MODE="source"
        if [[ $# -ge 2 && "$2" != -* ]]; then
          SOURCE_DIR="$2"
          shift 2
        else
          shift 1
        fi
        ;;
      --mode)
        [[ $# -ge 2 ]] || die "--mode requires a value (ssh|wss|relay|hybrid)"
        MODE="$2"
        shift 2
        ;;
      --listen)
        [[ $# -ge 2 ]] || die "--listen requires an address"
        LISTEN_ADDR="$2"
        LISTEN_EXPLICIT=1
        shift 2
        ;;
      --wss-listen)
        [[ $# -ge 2 ]] || die "--wss-listen requires an address"
        WSS_LISTEN="$2"
        shift 2
        ;;
      --wss-public-url)
        [[ $# -ge 2 ]] || die "--wss-public-url requires a URL"
        WSS_PUBLIC_URL="$2"
        shift 2
        ;;
      --relay-url)
        [[ $# -ge 2 ]] || die "--relay-url requires a URL"
        RELAY_URL="$2"
        shift 2
        ;;
      --relay-key)
        [[ $# -ge 2 ]] || die "--relay-key requires a value"
        RELAY_KEY="$2"
        RELAY_KEY_EXPLICIT=1
        shift 2
        ;;
      --relay-key-file)
        [[ $# -ge 2 ]] || die "--relay-key-file requires a path"
        RELAY_KEY_FILE="$2"
        RELAY_KEY_EXPLICIT=1
        shift 2
        ;;
      --scope)
        [[ $# -ge 2 ]] || die "--scope requires a value (auto|user|system)"
        SCOPE="$2"
        shift 2
        ;;
      --service-user)
        [[ $# -ge 2 ]] || die "--service-user requires a username"
        SERVICE_USER="$2"
        shift 2
        ;;
      --home)
        [[ $# -ge 2 ]] || die "--home requires a directory path"
        SKEIN_HOME_ARG="$2"
        shift 2
        ;;
      --bin-dir)
        [[ $# -ge 2 ]] || die "--bin-dir requires a directory path"
        BIN_DIR_ARG="$2"
        shift 2
        ;;
      --updates-dir)
        [[ $# -ge 2 ]] || die "--updates-dir requires a directory path"
        UPDATES_DIR="$2"
        UPDATES_DIR_EXPLICIT=1
        shift 2
        ;;
      --disable-online-pricing)
        DISABLE_ONLINE_PRICING=1
        DISABLE_ONLINE_PRICING_EXPLICIT=1
        shift
        ;;
      --no-systemd)
        NO_SYSTEMD=1
        shift
        ;;
      --keep-config)
        KEEP_CONFIG=1
        shift
        ;;
      --pair)
        RUN_PAIR=1
        shift
        ;;
      --upgrade)
        ACTION="upgrade"
        KEEP_CONFIG=1
        shift
        ;;
      --status)
        ACTION="status"
        shift
        ;;
      --uninstall)
        ACTION="uninstall"
        shift
        ;;
      --purge)
        PURGE=1
        shift
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        die "Unknown argument: $1 (use --help for usage)"
        ;;
    esac
  done
}

detect_platform() {
  local os_name machine
  os_name="$(uname -s)"
  [[ "$os_name" == "Linux" ]] || die "This installer only supports Linux (detected: ${os_name})."

  machine="$(uname -m)"
  case "$machine" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) die "Unsupported Linux architecture: ${machine} (supported: amd64, arm64)" ;;
  esac
}

validate_options() {
  case "$MODE" in
    ssh|wss|relay|hybrid) ;;
    *) die "Invalid --mode '${MODE}'. Must be one of: ssh, wss, relay, hybrid" ;;
  esac

  case "$SCOPE" in
    auto|user|system) ;;
    *) die "Invalid --scope '${SCOPE}'. Must be one of: auto, user, system" ;;
  esac

  if [[ "$ACTION" == "install" ]]; then
    if [[ "$MODE" == "relay" || "$MODE" == "hybrid" ]]; then
      if [[ "$KEEP_CONFIG" -eq 0 && -z "$RELAY_URL" ]]; then
        die "--relay-url is required when --mode is '${MODE}'"
      fi
    fi
    if [[ "$MODE" == "wss" || "$MODE" == "hybrid" ]]; then
      if [[ -z "$WSS_LISTEN" ]]; then
        WSS_LISTEN="0.0.0.0:49280"
      fi
    fi
  fi

  if [[ "$PURGE" -eq 1 && "$ACTION" != "uninstall" ]]; then
    die "--purge can only be used together with --uninstall"
  fi

  if [[ -n "$RELAY_KEY_FILE" ]]; then
    [[ -r "$RELAY_KEY_FILE" ]] || die "Cannot read --relay-key-file: ${RELAY_KEY_FILE}"
    RELAY_KEY="$(tr -d '\r\n' < "$RELAY_KEY_FILE")"
  elif [[ "$RELAY_KEY_EXPLICIT" -eq 0 && -n "${SKEIN_DEPLOY_RELAY_KEY:-}" ]]; then
    RELAY_KEY="$(printf '%s' "$SKEIN_DEPLOY_RELAY_KEY" | tr -d '\r\n')"
    RELAY_KEY_EXPLICIT=1
  fi
  unset SKEIN_DEPLOY_RELAY_KEY || true
}

lookup_user_home() {
  local user="$1"
  local entry=""
  if command -v getent >/dev/null 2>&1; then
    entry="$(getent passwd "$user" 2>/dev/null || true)"
  else
    entry="$(awk -F: -v u="$user" '$1 == u { print; exit }' /etc/passwd 2>/dev/null || true)"
  fi
  if [[ -n "$entry" ]]; then
    printf '%s' "$entry" | cut -d: -f6
  fi
}

lookup_user_group() {
  local user="$1"
  id -gn "$user" 2>/dev/null || printf '%s' "$user"
}

ensure_system_service_user() {
  if [[ -n "$SERVICE_USER" ]]; then
    id "$SERVICE_USER" >/dev/null 2>&1 || die "Specified --service-user '${SERVICE_USER}' does not exist."
    TARGET_USER="$SERVICE_USER"
  elif [[ -n "${SUDO_USER:-}" && "${SUDO_USER}" != "root" ]] && id "${SUDO_USER}" >/dev/null 2>&1; then
    TARGET_USER="${SUDO_USER}"
  else
    TARGET_USER="skein"
    if ! id "$TARGET_USER" >/dev/null 2>&1; then
      local login_shell="/bin/sh"
      [[ -x /bin/bash ]] && login_shell="/bin/bash"
      log_info "Creating dedicated service account '${TARGET_USER}' (home: /var/lib/skein)..."
      if command -v useradd >/dev/null 2>&1; then
        useradd --system --create-home --home-dir /var/lib/skein --shell "$login_shell" "$TARGET_USER"
      elif command -v adduser >/dev/null 2>&1; then
        adduser --system --group --home /var/lib/skein --shell "$login_shell" "$TARGET_USER"
      else
        die "Cannot create user '${TARGET_USER}': neither useradd nor adduser is available. Pass --service-user <existing-user>."
      fi
    fi
  fi
  TARGET_GROUP="$(lookup_user_group "$TARGET_USER")"
  TARGET_USER_HOME="$(lookup_user_home "$TARGET_USER")"
  [[ -n "$TARGET_USER_HOME" ]] || die "Unable to determine home directory for user '${TARGET_USER}'."
}

resolve_scope_and_paths() {
  if [[ "$SCOPE" == "auto" ]]; then
    if [[ "$(id -u)" -eq 0 ]]; then
      SCOPE="system"
    else
      SCOPE="user"
    fi
  fi

  if [[ "$SCOPE" == "system" ]]; then
    if [[ "$(id -u)" -ne 0 && "$ACTION" != "status" ]]; then
      die "--scope system requires root privileges (re-run with sudo or use --scope user)."
    fi
    if [[ "$ACTION" == "status" && "$(id -u)" -ne 0 ]]; then
      if [[ -n "$SERVICE_USER" ]]; then
        TARGET_USER="$SERVICE_USER"
      elif [[ -n "${SUDO_USER:-}" && "${SUDO_USER}" != "root" ]]; then
        TARGET_USER="$SUDO_USER"
      elif id "skein" >/dev/null 2>&1; then
        TARGET_USER="skein"
      else
        TARGET_USER="$(id -un)"
      fi
      TARGET_GROUP="$(lookup_user_group "$TARGET_USER")"
      TARGET_USER_HOME="$(lookup_user_home "$TARGET_USER")"
    else
      ensure_system_service_user
    fi
    BIN_DIR="${BIN_DIR_ARG:-/usr/local/bin}"
    if [[ -n "$SKEIN_HOME_ARG" ]]; then
      SKEIN_HOME="$SKEIN_HOME_ARG"
    elif [[ "$TARGET_USER" == "skein" && "$TARGET_USER_HOME" == "/var/lib/skein" ]]; then
      SKEIN_HOME="/var/lib/skein/.skein"
    else
      SKEIN_HOME="${TARGET_USER_HOME}/.skein"
    fi
    UNIT_PATH="/etc/systemd/system/skeind.service"
  else
    if [[ "$(id -u)" -eq 0 ]]; then
      log_warn "Running --scope user as root; consider --scope system or running as your regular user."
    fi
    TARGET_USER="$(id -un)"
    TARGET_GROUP="$(lookup_user_group "$TARGET_USER")"
    TARGET_USER_HOME="${HOME:-$(lookup_user_home "$TARGET_USER")}"
    BIN_DIR="${BIN_DIR_ARG:-${TARGET_USER_HOME}/.local/bin}"
    SKEIN_HOME="${SKEIN_HOME_ARG:-${INHERITED_SKEIN_HOME:-${TARGET_USER_HOME}/.skein}}"
    UNIT_PATH="${XDG_CONFIG_HOME:-${TARGET_USER_HOME}/.config}/systemd/user/skeind.service"
  fi

  BIN_PATH="${BIN_DIR}/skeind"
  ENV_FILE="${SKEIN_HOME}/skeind.env"
  CONFIG_FILE="${SKEIN_HOME}/config.toml"
}

ensure_user_systemd_env() {
  local uid
  uid="$(id -u)"
  if [[ -z "${XDG_RUNTIME_DIR:-}" && -d "/run/user/${uid}" ]]; then
    export XDG_RUNTIME_DIR="/run/user/${uid}"
  fi
  if [[ -z "${DBUS_SESSION_BUS_ADDRESS:-}" && -S "/run/user/${uid}/bus" ]]; then
    export DBUS_SESSION_BUS_ADDRESS="unix:path=/run/user/${uid}/bus"
  fi
}

run_systemctl() {
  if [[ "$SCOPE" == "system" ]]; then
    systemctl "$@"
  else
    ensure_user_systemd_env
    systemctl --user "$@"
  fi
}

run_as_target_user() {
  if [[ "$SCOPE" == "system" && "$(id -u)" -eq 0 && "$TARGET_USER" != "root" ]]; then
    if command -v runuser >/dev/null 2>&1; then
      runuser -u "$TARGET_USER" -- "$@"
    else
      local escaped="" arg
      for arg in "$@"; do
        escaped+=" $(printf '%q' "$arg")"
      done
      su -s /bin/sh "$TARGET_USER" -c "${escaped# }"
    fi
  else
    "$@"
  fi
}

find_source_repo() {
  if [[ -n "$SOURCE_DIR" ]]; then
    [[ -f "${SOURCE_DIR}/cmd/skeind/main.go" ]] || die "Not a skein source checkout: ${SOURCE_DIR} (missing cmd/skeind/main.go)"
    (cd "$SOURCE_DIR" && pwd)
    return 0
  fi
  if [[ -f "${PWD}/cmd/skeind/main.go" ]]; then
    printf '%s' "$PWD"
    return 0
  fi
  local candidate
  candidate="$(cd "${SCRIPT_DIR}/../.." 2>/dev/null && pwd || true)"
  if [[ -n "$candidate" && -f "${candidate}/cmd/skeind/main.go" ]]; then
    printf '%s' "$candidate"
    return 0
  fi
  return 1
}

verify_sha256() {
  local file="$1" expected="$2"
  local actual=""
  expected="$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]')"
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | awk '{print tolower($1)}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | awk '{print tolower($1)}')"
  else
    die "Cannot verify --sha256: neither sha256sum nor shasum is available."
  fi
  [[ "$actual" == "$expected" ]] || die "SHA-256 mismatch for downloaded binary (expected ${expected}, got ${actual})."
}

acquire_binary() {
  local staged="${TMP_DIR}/skeind"

  if [[ "$SOURCE_MODE" == "auto" ]]; then
    if find_source_repo >/dev/null 2>&1; then
      SOURCE_MODE="source"
    else
      die "No binary source specified. Provide --binary <path>, --url <url>, or run inside a skein git checkout (--from-source)."
    fi
  fi

  case "$SOURCE_MODE" in
    binary)
      [[ -f "$LOCAL_BINARY" ]] || die "Local binary not found: ${LOCAL_BINARY}"
      cp -- "$LOCAL_BINARY" "$staged"
      chmod 0755 "$staged"
      log_info "Staged prebuilt binary from ${LOCAL_BINARY}"
      ;;
    url)
      log_info "Downloading skeind from ${DOWNLOAD_URL}..."
      if command -v curl >/dev/null 2>&1; then
        curl -fsSL --retry 3 -o "$staged" "$DOWNLOAD_URL"
      elif command -v wget >/dev/null 2>&1; then
        wget -qO "$staged" "$DOWNLOAD_URL"
      else
        die "Cannot download --url: neither curl nor wget is installed."
      fi
      if [[ -n "$DOWNLOAD_SHA256" ]]; then
        verify_sha256 "$staged" "$DOWNLOAD_SHA256"
        log_info "SHA-256 verified."
      fi
      chmod 0755 "$staged"
      ;;
    source)
      local repo_dir
      repo_dir="$(find_source_repo)" || die "Cannot locate skein source checkout (missing cmd/skeind/main.go)."
      command -v go >/dev/null 2>&1 || die "'go' toolchain is required for --from-source builds."
      log_info "Building static skeind (linux/${ARCH}, CGO_ENABLED=0) from ${repo_dir}..."
      (
        cd "$repo_dir"
        GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
          go build -trimpath -ldflags="-s -w" -o "$staged" ./cmd/skeind
      )
      chmod 0755 "$staged"
      ;;
    *)
      die "Unexpected binary acquisition mode: ${SOURCE_MODE}"
      ;;
  esac

  # Sanity-check binary executes cleanly on this host
  if ! "$staged" -version >/dev/null 2>&1; then
    die "Staged skeind binary failed '-version' check (architecture mismatch or corrupt binary)."
  fi
}

install_binary() {
  local staged="${TMP_DIR}/skeind"
  mkdir -p -- "$BIN_DIR"
  local tmp_target="${BIN_PATH}.tmp.$$"
  install -m 0755 "$staged" "$tmp_target"
  mv -f -- "$tmp_target" "$BIN_PATH"
  log_info "Installed binary to ${BIN_PATH} ($("$BIN_PATH" -version 2>/dev/null || printf 'unknown version'))"
}

toml_escape() {
  local s="$1"
  s="${s//\\/\\\\}"
  s="${s//\"/\\\"}"
  printf '%s' "$s"
}

env_escape() {
  local s="$1"
  s="${s//\\/\\\\}"
  s="${s//\"/\\\"}"
  s="${s//\$/\\\$}"
  s="${s//\`/\\\`}"
  printf '"%s"' "$s"
}

read_existing_env_value() {
  local file="$1" key="$2"
  [[ -r "$file" ]] || return 0
  local line=""
  line="$(grep -E "^${key}=" "$file" 2>/dev/null | tail -n1 || true)"
  [[ -n "$line" ]] || return 0
  local val="${line#*=}"
  if [[ "$val" == \"*\" && "$val" == *\" ]]; then
    val="${val#\"}"
    val="${val%\"}"
    val="${val//\\\"/\"}"
    val="${val//\\\$/\$}"
    val="${val//\\\`/\`}"
    val="${val//\\\\/\\}"
  elif [[ "$val" == \'*\' && "$val" == *\' ]]; then
    val="${val#\'}"
    val="${val%\'}"
  fi
  printf '%s' "$val"
}

resolve_service_path() {
  local base_path=""
  if [[ "$SCOPE" == "system" && "$(id -u)" -eq 0 && "$TARGET_USER" != "root" ]]; then
    # Capture target user's login shell PATH so coding agents (git, node, claude, codex, agy, opencode) are found.
    base_path="$(su - "$TARGET_USER" -c 'printf %s "$PATH"' 2>/dev/null | tail -n1 || true)"
  else
    base_path="${PATH:-}"
  fi

  local fallback="/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
  [[ -n "$base_path" ]] || base_path="$fallback"

  # Append common user-local agent toolchains if present and not already on PATH.
  local extra_dirs=(
    "$BIN_DIR"
    "${TARGET_USER_HOME}/.local/bin"
    "${TARGET_USER_HOME}/.npm-global/bin"
    "${TARGET_USER_HOME}/.pnpm"
    "${TARGET_USER_HOME}/.cargo/bin"
    "${TARGET_USER_HOME}/go/bin"
    "/usr/local/bin"
    "/usr/bin"
    "/bin"
  )
  local dir
  for dir in "${extra_dirs[@]}"; do
    [[ -n "$dir" ]] || continue
    case ":${base_path}:" in
      *":${dir}:"*) ;;
      *)
        if [[ -d "$dir" || "$dir" == "$BIN_DIR" ]]; then
          base_path="${base_path}:${dir}"
        fi
        ;;
    esac
  done
  printf '%s' "$base_path"
}

ensure_home_dir() {
  mkdir -p -- "$SKEIN_HOME"
  chmod 0700 "$SKEIN_HOME"
  if [[ "$SCOPE" == "system" && "$(id -u)" -eq 0 ]]; then
    chown "${TARGET_USER}:${TARGET_GROUP}" "$SKEIN_HOME"
  fi
}

write_env_file() {
  local effective_relay_key=""
  local effective_updates_dir=""
  local effective_disable_pricing="0"

  if [[ "$RELAY_KEY_EXPLICIT" -eq 1 ]]; then
    effective_relay_key="$RELAY_KEY"
  elif [[ -r "$ENV_FILE" ]]; then
    effective_relay_key="$(read_existing_env_value "$ENV_FILE" "SKEIN_RELAY_KEY")"
  fi

  if [[ "$UPDATES_DIR_EXPLICIT" -eq 1 ]]; then
    effective_updates_dir="$UPDATES_DIR"
  elif [[ -r "$ENV_FILE" ]]; then
    effective_updates_dir="$(read_existing_env_value "$ENV_FILE" "SKEIN_UPDATES_DIR")"
  fi

  if [[ "$DISABLE_ONLINE_PRICING_EXPLICIT" -eq 1 ]]; then
    effective_disable_pricing="1"
  elif [[ -r "$ENV_FILE" ]]; then
    local prev_pricing
    prev_pricing="$(read_existing_env_value "$ENV_FILE" "SKEIN_DISABLE_ONLINE_PRICING")"
    [[ "$prev_pricing" == "1" || "$prev_pricing" == "true" ]] && effective_disable_pricing="1"
  fi

  local resolved_path
  resolved_path="$(resolve_service_path)"

  local tmp_env="${TMP_DIR}/skeind.env"
  (
    umask 077
    {
      printf '# Generated by %s (mode 0600 — keep secrets here, never in systemd ExecStart)\n' "$SCRIPT_NAME"
      printf 'SKEIN_HOME=%s\n' "$(env_escape "$SKEIN_HOME")"
      printf 'PATH=%s\n' "$(env_escape "$resolved_path")"
      if [[ -n "$effective_updates_dir" ]]; then
        printf 'SKEIN_UPDATES_DIR=%s\n' "$(env_escape "$effective_updates_dir")"
      fi
      if [[ "$effective_disable_pricing" == "1" ]]; then
        printf 'SKEIN_DISABLE_ONLINE_PRICING=1\n'
      fi
      if [[ -n "$effective_relay_key" ]]; then
        printf 'SKEIN_RELAY_KEY=%s\n' "$(env_escape "$effective_relay_key")"
      fi
    } > "$tmp_env"
  )

  local dest_tmp="${ENV_FILE}.tmp.$$"
  install -m 0600 "$tmp_env" "$dest_tmp"
  if [[ "$SCOPE" == "system" && "$(id -u)" -eq 0 ]]; then
    chown "${TARGET_USER}:${TARGET_GROUP}" "$dest_tmp"
  fi
  mv -f -- "$dest_tmp" "$ENV_FILE"
  chmod 0600 "$ENV_FILE"
  log_info "Wrote environment file ${ENV_FILE} (0600)"
}

write_config_toml() {
  if [[ -f "$CONFIG_FILE" && "$KEEP_CONFIG" -eq 1 ]]; then
    log_info "Keeping existing ${CONFIG_FILE} (--keep-config / --upgrade)"
    return 0
  fi

  local cfg_wss_listen="" cfg_wss_public="" cfg_relay_url="" cfg_relay_auto="false"
  case "$MODE" in
    ssh)
      cfg_wss_listen=""
      cfg_wss_public=""
      cfg_relay_url=""
      cfg_relay_auto="false"
      ;;
    wss)
      cfg_wss_listen="$WSS_LISTEN"
      cfg_wss_public="$WSS_PUBLIC_URL"
      cfg_relay_url=""
      cfg_relay_auto="false"
      ;;
    relay)
      cfg_wss_listen=""
      cfg_wss_public=""
      cfg_relay_url="$RELAY_URL"
      cfg_relay_auto="true"
      ;;
    hybrid)
      cfg_wss_listen="$WSS_LISTEN"
      cfg_wss_public="$WSS_PUBLIC_URL"
      cfg_relay_url="$RELAY_URL"
      cfg_relay_auto="true"
      ;;
  esac

  local daemon_block="${TMP_DIR}/daemon.toml"
  {
    printf '[daemon]\n'
    printf 'loopback_listen = "%s"\n' "$(toml_escape "$LISTEN_ADDR")"
    printf 'wss_listen = "%s"\n' "$(toml_escape "$cfg_wss_listen")"
    if [[ -n "$cfg_wss_public" ]]; then
      printf 'wss_public_url = "%s"\n' "$(toml_escape "$cfg_wss_public")"
    fi
    printf 'relay_url = "%s"\n' "$(toml_escape "$cfg_relay_url")"
    printf '# relay_key is loaded from SKEIN_RELAY_KEY in skeind.env (0600)\n'
    printf 'relay_auto_bind = %s\n' "$cfg_relay_auto"
    if [[ -n "$UPDATES_DIR" ]]; then
      printf 'updates_dir = "%s"\n' "$(toml_escape "$UPDATES_DIR")"
    fi
  } > "$daemon_block"

  local merged="${TMP_DIR}/config.toml"
  if [[ -f "$CONFIG_FILE" ]]; then
    local stamp backup_path
    stamp="$(date +%Y%m%d-%H%M%S)"
    backup_path="${CONFIG_FILE}.bak.${stamp}"
    install -m 0600 "$CONFIG_FILE" "$backup_path"
    if [[ "$SCOPE" == "system" && "$(id -u)" -eq 0 ]]; then
      chown "${TARGET_USER}:${TARGET_GROUP}" "$backup_path"
    fi
    log_info "Backed up existing config to ${backup_path}"

    # Preserve all top-level keys and non-[daemon] tables; drop only the existing [daemon] table.
    awk '
      BEGIN { in_daemon = 0 }
      /^[[:space:]]*\[daemon\][[:space:]]*(#.*)?$/ { in_daemon = 1; next }
      /^[[:space:]]*\[[^]]+\]/ { in_daemon = 0 }
      !in_daemon { print }
    ' "$CONFIG_FILE" > "$merged"

    # Trim trailing blank lines cleanly before appending the new [daemon] section.
    awk '
      { lines[NR] = $0 }
      END {
        last = NR
        while (last > 0 && lines[last] ~ /^[[:space:]]*$/) { last-- }
        for (i = 1; i <= last; i++) { print lines[i] }
      }
    ' "$merged" > "${merged}.trimmed"
    mv -f -- "${merged}.trimmed" "$merged"

    if [[ -s "$merged" ]]; then
      printf '\n' >> "$merged"
    fi
    cat "$daemon_block" >> "$merged"
  else
    cp -- "$daemon_block" "$merged"
  fi

  local dest_tmp="${CONFIG_FILE}.tmp.$$"
  install -m 0600 "$merged" "$dest_tmp"
  if [[ "$SCOPE" == "system" && "$(id -u)" -eq 0 ]]; then
    chown "${TARGET_USER}:${TARGET_GROUP}" "$dest_tmp"
  fi
  mv -f -- "$dest_tmp" "$CONFIG_FILE"
  chmod 0600 "$CONFIG_FILE"
  log_info "Wrote configuration ${CONFIG_FILE} (0600, mode=${MODE})"
}

write_systemd_unit() {
  mkdir -p -- "$(dirname "$UNIT_PATH")"
  local tmp_unit="${TMP_DIR}/skeind.service"

  if [[ "$SCOPE" == "system" ]]; then
    cat > "$tmp_unit" <<EOF
[Unit]
Description=skeind headless multi-agent daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=${TARGET_USER}
Group=${TARGET_GROUP}
WorkingDirectory=${SKEIN_HOME}
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH} -home ${SKEIN_HOME}
Restart=on-failure
RestartSec=3
TimeoutStopSec=15
KillSignal=SIGTERM
NoNewPrivileges=true
UMask=0077
PrivateTmp=true
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
EOF
  else
    cat > "$tmp_unit" <<EOF
[Unit]
Description=skeind headless multi-agent daemon (user)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=${SKEIN_HOME}
EnvironmentFile=${ENV_FILE}
ExecStart=${BIN_PATH} -home ${SKEIN_HOME}
Restart=on-failure
RestartSec=3
TimeoutStopSec=15
KillSignal=SIGTERM
NoNewPrivileges=true
UMask=0077
LimitNOFILE=65536

[Install]
WantedBy=default.target
EOF
  fi

  install -m 0644 "$tmp_unit" "$UNIT_PATH"
  log_info "Installed systemd unit ${UNIT_PATH}"
}

enable_and_start_service() {
  command -v systemctl >/dev/null 2>&1 || die "systemctl not found. Re-run with --no-systemd to install without systemd."

  run_systemctl daemon-reload
  run_systemctl enable skeind.service >/dev/null 2>&1 || run_systemctl enable skeind.service
  run_systemctl restart skeind.service

  if [[ "$SCOPE" == "user" ]]; then
    if command -v loginctl >/dev/null 2>&1; then
      if loginctl enable-linger "$TARGET_USER" >/dev/null 2>&1; then
        log_info "Enabled systemd user lingering for '${TARGET_USER}' (daemon persists after logout)."
      else
        log_warn "Could not enable linger via 'loginctl enable-linger ${TARGET_USER}'."
        log_warn "Run 'sudo loginctl enable-linger ${TARGET_USER}' if you want skeind to stay running after SSH logout."
      fi
    else
      log_warn "loginctl not found; user service may stop on logout unless lingering is enabled."
    fi
  fi
}

json_get_string() {
  local file="$1" key="$2"
  [[ -r "$file" ]] || return 0
  sed -nE "s/.*\"${key}\"[[:space:]]*:[[:space:]]*\"([^\"]*)\".*/\1/p" "$file" | head -n1
}

json_get_number() {
  local file="$1" key="$2"
  [[ -r "$file" ]] || return 0
  sed -nE "s/.*\"${key}\"[[:space:]]*:[[:space:]]*([0-9]+).*/\1/p" "$file" | head -n1
}

probe_healthz() {
  local addr="$1"
  [[ -n "$addr" ]] || return 1
  local url="http://${addr}/healthz"

  if command -v curl >/dev/null 2>&1; then
    curl -fsS --noproxy '*' --max-time 2 "$url" >/dev/null 2>&1
    return $?
  fi
  if command -v wget >/dev/null 2>&1; then
    wget -qO- --no-proxy --timeout=2 "$url" >/dev/null 2>&1
    return $?
  fi

  local host port
  if [[ "$addr" == \[*\]* ]]; then
    host="${addr#\[}"
    host="${host%%\]*}"
    port="${addr##*:}"
  else
    host="${addr%:*}"
    port="${addr##*:}"
  fi
  [[ -n "$host" && -n "$port" ]] || return 1

  local status_line=""
  if exec 3<>"/dev/tcp/${host}/${port}" 2>/dev/null; then
    printf 'GET /healthz HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n' "$addr" >&3
    IFS= read -r -t 2 status_line <&3 || true
    exec 3<&- 3>&-
    [[ "$status_line" =~ ^HTTP/[0-9.]+\ 2[0-9]{2} ]]
    return $?
  fi
  return 1
}

wait_for_health() {
  local endpoint_file="${SKEIN_HOME}/daemon.json"
  local attempt=0 max_attempts=24
  local addr=""
  while [[ $attempt -lt $max_attempts ]]; do
    if [[ -r "$endpoint_file" ]]; then
      addr="$(json_get_string "$endpoint_file" "listen_addr")"
      if [[ -n "$addr" ]] && probe_healthz "$addr"; then
        return 0
      fi
    fi
    sleep 0.5
    attempt=$((attempt + 1))
  done
  return 1
}

read_config_daemon_value() {
  local key="$1"
  [[ -r "$CONFIG_FILE" ]] || return 0
  awk -v k="$key" '
    /^[[:space:]]*\[daemon\][[:space:]]*(#.*)?$/ { in_daemon = 1; next }
    /^[[:space:]]*\[[^]]+\]/ { in_daemon = 0 }
    in_daemon && $0 ~ "^[[:space:]]*" k "[[:space:]]*=" {
      sub(/^[^=]*=[[:space:]]*/, "")
      sub(/[[:space:]]*(#.*)?$/, "")
      gsub(/^"|"$/, "")
      print
      exit
    }
  ' "$CONFIG_FILE"
}

print_summary() {
  local healthy="$1"
  local endpoint_file="${SKEIN_HOME}/daemon.json"
  local version listen_addr ws_url pid host_name
  version="$("$BIN_PATH" -version 2>/dev/null || printf 'unknown')"
  listen_addr="$(json_get_string "$endpoint_file" "listen_addr")"
  ws_url="$(json_get_string "$endpoint_file" "ws_url")"
  pid="$(json_get_number "$endpoint_file" "pid")"
  host_name="$(hostname -f 2>/dev/null || hostname 2>/dev/null || printf '<server>')"

  local eff_wss_listen eff_relay_url
  eff_wss_listen="$(read_config_daemon_value "wss_listen")"
  eff_relay_url="$(read_config_daemon_value "relay_url")"
  local display_listen="${listen_addr:-$LISTEN_ADDR}"
  local local_port="${display_listen##*:}"
  [[ "$local_port" =~ ^[0-9]+$ ]] || local_port="49100"

  printf '\n'
  printf '============================================================\n'
  printf '  skeind deployment summary\n'
  printf '============================================================\n'
  printf '  Version       : %s\n' "$version"
  printf '  Binary        : %s\n' "$BIN_PATH"
  printf '  Home dir      : %s\n' "$SKEIN_HOME"
  printf '  Config        : %s\n' "$CONFIG_FILE"
  printf '  Env file      : %s (0600)\n' "$ENV_FILE"
  printf '  Service scope : %s (user: %s)\n' "$SCOPE" "$TARGET_USER"
  if [[ "$NO_SYSTEMD" -eq 0 ]]; then
    printf '  Systemd unit  : %s\n' "$UNIT_PATH"
  else
    printf '  Systemd unit  : disabled (--no-systemd)\n'
  fi

  if [[ "$NO_SYSTEMD" -eq 1 ]]; then
    printf '  Health        : not started (--no-systemd)\n'
  elif [[ "$healthy" -eq 1 ]]; then
    printf '  Health        : HEALTHY (pid=%s, listen=%s)\n' "${pid:-?}" "$display_listen"
    [[ -n "$ws_url" ]] && printf '  Loopback WS   : %s\n' "$ws_url"
  else
    printf '  Health        : UNHEALTHY / TIMED OUT after 12s\n'
  fi

  printf '\n'
  if [[ "$NO_SYSTEMD" -eq 1 ]]; then
    printf '  Start in foreground:\n'
    printf '    set -a && . %q && set +a && exec %q -home %q\n\n' "$ENV_FILE" "$BIN_PATH" "$SKEIN_HOME"
  else
    if [[ "$SCOPE" == "system" ]]; then
      printf '  Logs          : sudo journalctl -u skeind -f\n'
      printf '  Service ctrl  : sudo systemctl status|restart|stop skeind\n'
    else
      printf '  Logs          : journalctl --user -u skeind -f\n'
      printf '  Service ctrl  : systemctl --user status|restart|stop skeind\n'
    fi
  fi

  printf '  SSH tunnel    : ssh -N -L %s:%s %s@%s\n' "$local_port" "$display_listen" "$TARGET_USER" "$host_name"

  if [[ -n "$eff_wss_listen" ]]; then
    local wss_port="${eff_wss_listen##*:}"
    printf '  WSS listen    : %s\n' "$eff_wss_listen"
    if [[ "$wss_port" =~ ^[0-9]+$ ]]; then
      printf '  Firewall (UFW): sudo ufw allow %s/tcp\n' "$wss_port"
      printf '  Firewall (fxd): sudo firewall-cmd --permanent --add-port=%s/tcp && sudo firewall-cmd --reload\n' "$wss_port"
    fi
  fi

  if [[ -n "$eff_relay_url" ]]; then
    printf '  E2EE Relay    : %s (auto-bind enabled)\n' "$eff_relay_url"
  fi
  printf '  Pair CLI      : %s pair invite -home %s\n' "$BIN_PATH" "$SKEIN_HOME"
  if [[ "$SCOPE" == "user" ]]; then
    case ":${PATH:-}:" in
      *":${BIN_DIR}:"*) ;;
      *)
        printf '  PATH hint     : export PATH="%s:$PATH"\n' "$BIN_DIR"
        ;;
    esac
  fi
  printf '============================================================\n'
}

run_pair_invite() {
  printf '\n'
  log_info "Generating pairing invite..."
  local pair_args=("$BIN_PATH" "pair" "invite" "-home" "$SKEIN_HOME")
  if [[ -n "$WSS_PUBLIC_URL" ]]; then
    pair_args+=("-wss-url" "$WSS_PUBLIC_URL")
  fi
  run_as_target_user "${pair_args[@]}"
}

cmd_status() {
  local endpoint_file="${SKEIN_HOME}/daemon.json"
  local healthy=0
  local unit_state="unknown"

  printf 'skeind status (scope=%s, user=%s)\n' "$SCOPE" "$TARGET_USER"
  if [[ -x "$BIN_PATH" ]]; then
    printf '  Binary        : %s (%s)\n' "$BIN_PATH" "$("$BIN_PATH" -version 2>/dev/null || printf 'unknown')"
  else
    printf '  Binary        : %s (NOT INSTALLED)\n' "$BIN_PATH"
  fi
  printf '  Home dir      : %s\n' "$SKEIN_HOME"

  if command -v systemctl >/dev/null 2>&1; then
    unit_state="$(run_systemctl is-active skeind.service 2>/dev/null || true)"
    [[ -n "$unit_state" ]] || unit_state="inactive"
    printf '  Systemd state : %s (%s)\n' "$unit_state" "$UNIT_PATH"
  else
    printf '  Systemd state : systemctl not available\n'
  fi

  if [[ -r "$endpoint_file" ]]; then
    local listen_addr ws_url pid daemon_ver
    listen_addr="$(json_get_string "$endpoint_file" "listen_addr")"
    ws_url="$(json_get_string "$endpoint_file" "ws_url")"
    pid="$(json_get_number "$endpoint_file" "pid")"
    daemon_ver="$(json_get_string "$endpoint_file" "daemon_version")"
    printf '  Endpoint file : %s\n' "$endpoint_file"
    printf '  Listen addr   : %s\n' "${listen_addr:-<empty>}"
    printf '  WS URL        : %s\n' "${ws_url:-<empty>}"
    printf '  PID / Version : %s / %s\n' "${pid:-?}" "${daemon_ver:-?}"
    if [[ -n "$listen_addr" ]] && probe_healthz "$listen_addr"; then
      printf '  Healthz       : OK (http://%s/healthz)\n' "$listen_addr"
      healthy=1
    else
      printf '  Healthz       : FAILED (http://%s/healthz)\n' "${listen_addr:-<none>}"
    fi
  elif [[ -e "$endpoint_file" ]]; then
    printf '  Endpoint file : %s (permission denied; try sudo)\n' "$endpoint_file"
    printf '  Healthz       : UNKNOWN\n'
  else
    printf '  Endpoint file : %s (not found)\n' "$endpoint_file"
    printf '  Healthz       : STOPPED\n'
  fi

  [[ "$healthy" -eq 1 ]]
}

cmd_uninstall() {
  log_info "Uninstalling skeind (scope=${SCOPE})..."

  if [[ "$NO_SYSTEMD" -eq 0 ]] && command -v systemctl >/dev/null 2>&1; then
    run_systemctl stop skeind.service >/dev/null 2>&1 || true
    run_systemctl disable skeind.service >/dev/null 2>&1 || true
    if [[ -f "$UNIT_PATH" ]]; then
      rm -f -- "$UNIT_PATH"
      log_info "Removed systemd unit ${UNIT_PATH}"
    fi
    run_systemctl daemon-reload >/dev/null 2>&1 || true
  fi

  if [[ -f "$BIN_PATH" ]]; then
    rm -f -- "$BIN_PATH"
    log_info "Removed binary ${BIN_PATH}"
  else
    log_info "Binary not present at ${BIN_PATH}"
  fi

  if [[ "$PURGE" -eq 1 ]]; then
    if [[ -d "$SKEIN_HOME" ]]; then
      case "$SKEIN_HOME" in
        /|/home|/root|/var|/var/lib|/tmp)
          die "Refusing to purge unsafe path: ${SKEIN_HOME}"
          ;;
      esac
      rm -rf -- "$SKEIN_HOME"
      log_info "Purged state directory ${SKEIN_HOME}"
    fi
  else
    log_info "Preserved state directory ${SKEIN_HOME} (pass --purge to delete it)."
  fi
}

cmd_install_or_upgrade() {
  acquire_binary
  ensure_home_dir
  install_binary

  if [[ "$ACTION" == "upgrade" ]]; then
    # Upgrade keeps config.toml untouched; only updates env file if explicit env flags were passed or env file is missing.
    if [[ ! -f "$ENV_FILE" || "$RELAY_KEY_EXPLICIT" -eq 1 || "$UPDATES_DIR_EXPLICIT" -eq 1 || "$DISABLE_ONLINE_PRICING_EXPLICIT" -eq 1 ]]; then
      write_env_file
    else
      log_info "Preserved existing ${ENV_FILE}"
    fi
    if [[ ! -f "$CONFIG_FILE" ]]; then
      KEEP_CONFIG=0
      write_config_toml
    else
      log_info "Preserved existing ${CONFIG_FILE}"
    fi
  else
    write_env_file
    write_config_toml
  fi

  local healthy=0
  if [[ "$NO_SYSTEMD" -eq 0 ]]; then
    if [[ "$ACTION" == "install" || ! -f "$UNIT_PATH" ]]; then
      write_systemd_unit
    fi
    enable_and_start_service
    log_info "Waiting for skeind health check (up to 12s)..."
    if wait_for_health; then
      healthy=1
    else
      log_warn "skeind did not become healthy within 12s."
      if [[ "$SCOPE" == "system" ]]; then
        log_warn "Inspect logs with: sudo journalctl -u skeind -n 50 --no-pager"
      else
        log_warn "Inspect logs with: journalctl --user -u skeind -n 50 --no-pager"
      fi
    fi
  fi

  print_summary "$healthy"

  if [[ "$RUN_PAIR" -eq 1 ]]; then
    if [[ "$NO_SYSTEMD" -eq 0 && "$healthy" -eq 0 ]]; then
      log_warn "Daemon did not report healthy yet; attempting 'skeind pair invite' anyway..."
    fi
    run_pair_invite
  fi

  if [[ "$NO_SYSTEMD" -eq 0 && "$healthy" -eq 0 ]]; then
    exit 1
  fi
}

main() {
  parse_args "$@"
  detect_platform
  validate_options
  resolve_scope_and_paths

  TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/skein-install.XXXXXX")"
  chmod 0700 "$TMP_DIR"

  case "$ACTION" in
    status)
      cmd_status
      ;;
    uninstall)
      cmd_uninstall
      ;;
    install|upgrade)
      cmd_install_or_upgrade
      ;;
    *)
      die "Unknown action: ${ACTION}"
      ;;
  esac
}

main "$@"
