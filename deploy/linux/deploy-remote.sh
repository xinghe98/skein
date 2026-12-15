#!/usr/bin/env bash
# Cross-compile and deploy skeind to a remote Linux server over SSH in one command.
# Runs from macOS or Linux workstations; cleans up all local and remote temp files on exit.

set -euo pipefail

SCRIPT_NAME="$(basename "${BASH_SOURCE[0]}")"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
INSTALLER_PATH="${SCRIPT_DIR}/install-skeind.sh"

TARGET=""
SSH_PORT=""
SSH_KEY=""
LOCAL_BINARY=""
RELAY_KEY=""
SCOPE="auto"
NEEDS_BINARY=1
REMOTE_ARGS=()

LOCAL_TMP=""
REMOTE_TMP=""
SSH_OPTS=()
SCP_OPTS=()

log_info() { printf '[deploy-remote] %s\n' "$*"; }
log_warn() { printf '[deploy-remote] WARN: %s\n' "$*" >&2; }
log_err()  { printf '[deploy-remote] ERROR: %s\n' "$*" >&2; }
die()      { log_err "$*"; exit 1; }

cleanup() {
  local rc=$?
  if [[ -n "${REMOTE_TMP:-}" && -n "${TARGET:-}" ]]; then
    ssh "${SSH_OPTS[@]}" "$TARGET" "rm -rf -- $(printf '%q' "$REMOTE_TMP")" >/dev/null 2>&1 || true
  fi
  if [[ -n "${LOCAL_TMP:-}" && -d "$LOCAL_TMP" ]]; then
    rm -rf -- "$LOCAL_TMP"
  fi
  exit "$rc"
}
trap cleanup EXIT INT TERM

usage() {
  cat <<EOF
Usage: ${SCRIPT_NAME} <user@host> [OPTIONS]

Cross-compile skeind locally and deploy it to a remote Linux server over SSH.

SSH & local build options:
  --ssh-port <port>           SSH port (default: 22)
  --ssh-key <path>            SSH identity private key file
  --binary <local-path>       Skip local Go cross-compile and upload this Linux binary

Remote install options (passed to install-skeind.sh):
  --mode <mode>               ssh (default) | wss | relay | hybrid
  --listen <addr>             Loopback listen address (default: 127.0.0.1:49100)
  --wss-listen <addr>         WSS listen address (default: 0.0.0.0:49280 in wss/hybrid)
  --wss-public-url <url>      Advertised wss:// URL for QR pairing
  --relay-url <url>           E2EE blind-forwarding relay URL (required for relay/hybrid)
  --relay-key <key>           Relay key / JWT (uploaded via 0600 temp file, never echoed)
  --scope <scope>             auto (default) | user | system
  --service-user <user>       System service account (system scope)
  --home <dir>                Remote skein home directory
  --bin-dir <dir>             Remote binary install directory
  --updates-dir <dir>         Remote self-hosted updates directory
  --disable-online-pricing    Set SKEIN_DISABLE_ONLINE_PRICING=1 on remote
  --no-systemd                Install binary and config without systemd
  --keep-config               Keep existing remote config.toml
  --pair                      Run 'skeind pair invite' on remote after healthy start
  --upgrade                   Upgrade binary, preserve config, restart service
  --uninstall                 Uninstall skeind on remote (preserves home unless --purge)
  --purge                     With --uninstall, delete remote home directory
  --status                    Inspect remote skeind status and /healthz
  -h, --help                  Show this help text
EOF
}

parse_args() {
  if [[ $# -eq 0 ]]; then
    usage
    exit 1
  fi

  while [[ $# -gt 0 ]]; do
    case "$1" in
      -h|--help)
        usage
        exit 0
        ;;
      --ssh-port)
        [[ $# -ge 2 ]] || die "--ssh-port requires a value"
        SSH_PORT="$2"
        shift 2
        ;;
      --ssh-key)
        [[ $# -ge 2 ]] || die "--ssh-key requires a path"
        SSH_KEY="$2"
        shift 2
        ;;
      --binary)
        [[ $# -ge 2 ]] || die "--binary requires a local path"
        LOCAL_BINARY="$2"
        shift 2
        ;;
      --relay-key)
        [[ $# -ge 2 ]] || die "--relay-key requires a value"
        RELAY_KEY="$2"
        shift 2
        ;;
      --scope)
        [[ $# -ge 2 ]] || die "--scope requires a value (auto|user|system)"
        SCOPE="$2"
        REMOTE_ARGS+=("--scope" "$2")
        shift 2
        ;;
      --mode|--listen|--wss-listen|--wss-public-url|--relay-url|--service-user|--home|--bin-dir|--updates-dir)
        [[ $# -ge 2 ]] || die "$1 requires a value"
        REMOTE_ARGS+=("$1" "$2")
        shift 2
        ;;
      --disable-online-pricing|--no-systemd|--keep-config|--pair|--upgrade|--purge)
        REMOTE_ARGS+=("$1")
        shift
        ;;
      --uninstall|--status)
        NEEDS_BINARY=0
        REMOTE_ARGS+=("$1")
        shift
        ;;
      -*)
        die "Unknown option: $1 (use --help for usage)"
        ;;
      *)
        if [[ -z "$TARGET" ]]; then
          TARGET="$1"
          shift
        else
          die "Unexpected positional argument: $1"
        fi
        ;;
    esac
  done

  [[ -n "$TARGET" ]] || die "Missing required target <user@host> (use --help for usage)"
}

find_repo_root() {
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
  die "Cannot locate skein repository root (missing cmd/skeind/main.go). Run inside the repo or pass --binary <path>."
}

main() {
  parse_args "$@"

  command -v ssh >/dev/null 2>&1 || die "'ssh' is required."
  command -v scp >/dev/null 2>&1 || die "'scp' is required."
  [[ -f "$INSTALLER_PATH" ]] || die "Missing installer script: ${INSTALLER_PATH}"

  if [[ -n "$SSH_PORT" ]]; then
    SSH_OPTS+=("-p" "$SSH_PORT")
    SCP_OPTS+=("-P" "$SSH_PORT")
  fi
  if [[ -n "$SSH_KEY" ]]; then
    [[ -r "$SSH_KEY" ]] || die "SSH key not readable: ${SSH_KEY}"
    SSH_OPTS+=("-i" "$SSH_KEY")
    SCP_OPTS+=("-i" "$SSH_KEY")
  fi

  LOCAL_TMP="$(mktemp -d "${TMPDIR:-/tmp}/skein-remote-deploy.XXXXXX")"
  chmod 0700 "$LOCAL_TMP"

  log_info "Probing remote host ${TARGET}..."
  local probe_out probe_line remote_os remote_machine remote_uid remote_arch
  probe_out="$(ssh "${SSH_OPTS[@]}" "$TARGET" 'printf "%s %s %s\n" "$(uname -s)" "$(uname -m)" "$(id -u)"')"
  probe_line="$(printf '%s\n' "$probe_out" | tail -n1)"
  read -r remote_os remote_machine remote_uid <<< "$probe_line"

  [[ "$remote_os" == "Linux" ]] || die "Remote host is not Linux (detected: ${remote_os:-unknown})."
  case "$remote_machine" in
    x86_64|amd64) remote_arch="amd64" ;;
    aarch64|arm64) remote_arch="arm64" ;;
    *) die "Unsupported remote Linux architecture: ${remote_machine}" ;;
  esac
  log_info "Remote detected: Linux/${remote_arch} (uid=${remote_uid})"

  local upload_binary=""
  if [[ "$NEEDS_BINARY" -eq 1 ]]; then
    if [[ -n "$LOCAL_BINARY" ]]; then
      [[ -f "$LOCAL_BINARY" ]] || die "Prebuilt binary not found: ${LOCAL_BINARY}"
      upload_binary="$LOCAL_BINARY"
      log_info "Using prebuilt binary: ${upload_binary}"
    else
      command -v go >/dev/null 2>&1 || die "'go' toolchain is required to cross-compile skeind (or pass --binary <path>)."
      local repo_root
      repo_root="$(find_repo_root)"
      upload_binary="${LOCAL_TMP}/skeind"
      log_info "Cross-compiling skeind (GOOS=linux GOARCH=${remote_arch} CGO_ENABLED=0)..."
      (
        cd "$repo_root"
        GOTOOLCHAIN=auto CGO_ENABLED=0 GOOS=linux GOARCH="$remote_arch" \
          go build -trimpath -ldflags="-s -w" -o "$upload_binary" ./cmd/skeind
      )
      chmod 0755 "$upload_binary"
    fi
  fi

  REMOTE_TMP="$(ssh "${SSH_OPTS[@]}" "$TARGET" 'd="$(mktemp -d /tmp/skein-deploy.XXXXXX)" && chmod 0700 "$d" && printf "%s" "$d"')"
  [[ -n "$REMOTE_TMP" ]] || die "Failed to create temporary directory on remote host."

  log_info "Uploading deployment payload to ${TARGET}..."
  scp -q "${SCP_OPTS[@]}" "$INSTALLER_PATH" "${TARGET}:${REMOTE_TMP}/install-skeind.sh"
  if [[ "$NEEDS_BINARY" -eq 1 ]]; then
    scp -q "${SCP_OPTS[@]}" "$upload_binary" "${TARGET}:${REMOTE_TMP}/skeind"
    REMOTE_ARGS+=("--binary" "${REMOTE_TMP}/skeind")
  fi

  if [[ -n "$RELAY_KEY" ]]; then
    local local_key_file="${LOCAL_TMP}/relay.key"
    (
      umask 077
      printf '%s' "$RELAY_KEY" > "$local_key_file"
    )
    scp -q "${SCP_OPTS[@]}" "$local_key_file" "${TARGET}:${REMOTE_TMP}/relay.key"
    ssh "${SSH_OPTS[@]}" "$TARGET" "chmod 0600 $(printf '%q' "${REMOTE_TMP}/relay.key")"
    REMOTE_ARGS+=("--relay-key-file" "${REMOTE_TMP}/relay.key")
  fi

  local remote_cmd=""
  if [[ "$SCOPE" == "system" && "$remote_uid" -ne 0 ]]; then
    remote_cmd="sudo bash $(printf '%q' "${REMOTE_TMP}/install-skeind.sh")"
  else
    remote_cmd="bash $(printf '%q' "${REMOTE_TMP}/install-skeind.sh")"
  fi

  local arg
  for arg in "${REMOTE_ARGS[@]}"; do
    remote_cmd+=" $(printf '%q' "$arg")"
  done

  local exec_ssh_opts=("${SSH_OPTS[@]}")
  if [[ -t 0 && -t 1 ]]; then
    exec_ssh_opts+=("-t")
  fi

  log_info "Executing remote installer..."
  ssh "${exec_ssh_opts[@]}" "$TARGET" "$remote_cmd"
}

main "$@"
