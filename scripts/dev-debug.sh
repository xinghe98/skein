#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${REPO_ROOT}/build/debug"

HOME_DIR="${REPO_ROOT}/.skein-dev"
USE_DEFAULT_HOME=0
LOCALE=""
LISTEN_ADDR="127.0.0.1:0"
WSS_LISTEN=""
RELAY_URL=""
RELAY_KEY=""
FRAME_STATS="8"
CPU_ONLY=0
AUTOMATION=0
AUTOMATION_SOCKET=""
SYMBOLS=0
NO_BUILD=0
KEEP_DAEMON=0
AUTOCLOSE_MS=0

usage() {
  cat <<'EOF'
Usage: scripts/dev-debug.sh [options]

One-click macOS/Linux debug launcher that builds and starts skeind + skein desktop together.

Options:
  --home <dir>                Override skein state/config directory (default: <repo>/.skein-dev)
  --use-default-home          Use default ~/.skein instead of isolated .skein-dev
  --locale <zh-CN|en-US>      Initial UI locale override
  --listen <addr>             skeind loopback listen address (default: 127.0.0.1:0)
  --wss-listen <addr>         Optional TLS 1.3 WSS listen address (e.g. 127.0.0.1:7390)
  --relay-url <url>           Optional external alma-relay base URL (e.g. https://relay.example.net)
  --relay-key <key>           Optional relay registration key / JWT forwarded to skeind (-relay-key)
  --frame-stats <val>         MYGO_FRAME_STATS threshold or "all" (default: 8; "" to disable)
  --cpu-only                  Force MYGO_GPU=0 software renderer
  --automation                Build desktop with -tags automation and expose MYGO_AUTOMATION socket
  --automation-socket <path>  Custom automation socket path (default: /tmp/skein-dev.sock)
  --symbols                   Build with -gcflags="all=-N -l" for Delve debugger
  --no-build                  Reuse existing binaries in build/debug/
  --keep-daemon               Leave skeind running after closing desktop window
  --autoclose-ms <ms>         Auto-close desktop window after N ms (smoke test)
  -h, --help                  Show this help message
EOF
}

abs_path() {
  case "$1" in
    /*) printf '%s\n' "$1" ;;
    *) printf '%s/%s\n' "$(pwd)" "$1" ;;
  esac
}

while [ $# -gt 0 ]; do
  case "$1" in
    --home)
      [ $# -ge 2 ] || { echo "Error: --home requires a path" >&2; exit 2; }
      HOME_DIR="$(abs_path "$2")"
      shift 2
      ;;
    --home=*)
      HOME_DIR="$(abs_path "${1#*=}")"
      shift
      ;;
    --use-default-home)
      USE_DEFAULT_HOME=1
      shift
      ;;
    --locale)
      [ $# -ge 2 ] || { echo "Error: --locale requires zh-CN or en-US" >&2; exit 2; }
      LOCALE="$2"
      shift 2
      ;;
    --locale=*)
      LOCALE="${1#*=}"
      shift
      ;;
    --listen)
      [ $# -ge 2 ] || { echo "Error: --listen requires an address" >&2; exit 2; }
      LISTEN_ADDR="$2"
      shift 2
      ;;
    --listen=*)
      LISTEN_ADDR="${1#*=}"
      shift
      ;;
    --wss-listen)
      [ $# -ge 2 ] || { echo "Error: --wss-listen requires an address" >&2; exit 2; }
      WSS_LISTEN="$2"
      shift 2
      ;;
    --wss-listen=*)
      WSS_LISTEN="${1#*=}"
      shift
      ;;
    --relay-url)
      [ $# -ge 2 ] || { echo "Error: --relay-url requires a URL" >&2; exit 2; }
      RELAY_URL="$2"
      shift 2
      ;;
    --relay-url=*)
      RELAY_URL="${1#*=}"
      shift
      ;;
    --relay-key)
      [ $# -ge 2 ] || { echo "Error: --relay-key requires a key" >&2; exit 2; }
      RELAY_KEY="$2"
      shift 2
      ;;
    --relay-key=*)
      RELAY_KEY="${1#*=}"
      shift
      ;;
    --frame-stats)
      [ $# -ge 2 ] || { echo "Error: --frame-stats requires a value" >&2; exit 2; }
      FRAME_STATS="$2"
      shift 2
      ;;
    --frame-stats=*)
      FRAME_STATS="${1#*=}"
      shift
      ;;
    --cpu-only)
      CPU_ONLY=1
      shift
      ;;
    --automation)
      AUTOMATION=1
      shift
      ;;
    --automation-socket)
      [ $# -ge 2 ] || { echo "Error: --automation-socket requires a path" >&2; exit 2; }
      AUTOMATION_SOCKET="$2"
      shift 2
      ;;
    --automation-socket=*)
      AUTOMATION_SOCKET="${1#*=}"
      shift
      ;;
    --symbols)
      SYMBOLS=1
      shift
      ;;
    --no-build)
      NO_BUILD=1
      shift
      ;;
    --keep-daemon)
      KEEP_DAEMON=1
      shift
      ;;
    --autoclose-ms)
      [ $# -ge 2 ] || { echo "Error: --autoclose-ms requires a number" >&2; exit 2; }
      AUTOCLOSE_MS="$2"
      shift 2
      ;;
    --autoclose-ms=*)
      AUTOCLOSE_MS="${1#*=}"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Error: unknown option '$1'" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if [ "${USE_DEFAULT_HOME}" -eq 1 ]; then
  HOME_DIR="${HOME}/.skein"
fi

if [ -n "${LOCALE}" ] && [ "${LOCALE}" != "zh-CN" ] && [ "${LOCALE}" != "en-US" ]; then
  echo "Error: --locale must be zh-CN or en-US (got '${LOCALE}')" >&2
  exit 2
fi

probe_healthz() {
  curl -fsS --max-time 1 "$1" >/dev/null 2>&1
}

daemon_healthz_url() {
  local ep_file="$1"
  [ -f "${ep_file}" ] || return 1
  local addr=""
  addr="$(sed -n 's/.*"listen_addr"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "${ep_file}" | head -n 1)"
  if [ -z "${addr}" ]; then
    local ws=""
    ws="$(sed -n 's/.*"ws_url"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "${ep_file}" | head -n 1)"
    addr="$(printf '%s' "${ws}" | sed -E 's#^[a-zA-Z]+://([^/]+).*#\1#')"
  fi
  [ -n "${addr}" ] || return 1
  case "${addr}" in
    https://*|wss://*)
      local hostport
      hostport="$(printf '%s' "${addr}" | sed -E 's#^[a-zA-Z]+://([^/]+).*#\1#')"
      printf 'https://%s/healthz\n' "${hostport}"
      ;;
    http://*|ws://*)
      local hostport
      hostport="$(printf '%s' "${addr}" | sed -E 's#^[a-zA-Z]+://([^/]+).*#\1#')"
      printf 'http://%s/healthz\n' "${hostport}"
      ;;
    *)
      printf 'http://%s/healthz\n' "${addr}"
      ;;
  esac
}

stop_pid() {
  local pid="$1"
  local label="$2"
  [ -n "${pid}" ] || return 0
  if kill -0 "${pid}" 2>/dev/null; then
    echo "[debug] Stopping ${label} (PID ${pid})..."
    kill -TERM "${pid}" 2>/dev/null || true
    local i=0
    while [ "${i}" -lt 30 ]; do
      if ! kill -0 "${pid}" 2>/dev/null; then
        return 0
      fi
      sleep 0.1
      i=$((i + 1))
    done
    kill -KILL "${pid}" 2>/dev/null || true
  fi
}

DAEMON_PID=""
SPAWNED_DAEMON=0
SOCK_CLEANUP=""

cleanup() {
  local exit_code=$?
  trap - EXIT INT TERM
  if [ "${SPAWNED_DAEMON}" -eq 1 ] && [ "${KEEP_DAEMON}" -eq 0 ]; then
    stop_pid "${DAEMON_PID}" "skeind"
  elif [ "${SPAWNED_DAEMON}" -eq 1 ] && [ "${KEEP_DAEMON}" -eq 1 ] && [ -n "${DAEMON_PID}" ]; then
    echo "[debug] Keeping skeind running in background (PID ${DAEMON_PID})"
  fi
  if [ -n "${SOCK_CLEANUP}" ] && [ -e "${SOCK_CLEANUP}" ]; then
    rm -f "${SOCK_CLEANUP}" || true
  fi
  exit "${exit_code}"
}
trap cleanup EXIT INT TERM

cd "${REPO_ROOT}"
export GOTOOLCHAIN="auto"
export CGO_ENABLED="0"

mkdir -p "${OUT_DIR}" "${HOME_DIR}"

DAEMON_BIN="${OUT_DIR}/skeind"
if [ "${AUTOMATION}" -eq 1 ]; then
  DESKTOP_BIN="${OUT_DIR}/skein-auto"
else
  DESKTOP_BIN="${OUT_DIR}/skein"
fi

if [ "${NO_BUILD}" -eq 0 ]; then
  DAEMON_BUILD_CMD=(go build)
  DESKTOP_BUILD_CMD=(go build)
  if [ "${SYMBOLS}" -eq 1 ]; then
    DAEMON_BUILD_CMD+=("-gcflags=all=-N -l")
    DESKTOP_BUILD_CMD+=("-gcflags=all=-N -l")
  fi
  if [ "${AUTOMATION}" -eq 1 ]; then
    DESKTOP_BUILD_CMD+=("-tags" "automation")
  fi

  echo "[debug] Building skeind -> ${DAEMON_BIN}"
  "${DAEMON_BUILD_CMD[@]}" -o "${DAEMON_BIN}" ./cmd/skeind

  echo "[debug] Building desktop -> ${DESKTOP_BIN}"
  "${DESKTOP_BUILD_CMD[@]}" -o "${DESKTOP_BIN}" ./apps/desktop
else
  for req in "${DAEMON_BIN}" "${DESKTOP_BIN}"; do
    if [ ! -x "${req}" ]; then
      echo "Error: missing executable '${req}'. Re-run without --no-build." >&2
      exit 1
    fi
  done
fi

ENDPOINT_FILE="${HOME_DIR}/daemon.json"
EXISTING_HEALTH=""
if EXISTING_HEALTH="$(daemon_healthz_url "${ENDPOINT_FILE}" 2>/dev/null)" && probe_healthz "${EXISTING_HEALTH}"; then
  echo "[debug] Reusing running skeind (${EXISTING_HEALTH}, home=${HOME_DIR})"
else
  rm -f "${ENDPOINT_FILE}" || true
  DAEMON_ARGS=("-home" "${HOME_DIR}" "-listen" "${LISTEN_ADDR}")
  if [ -n "${WSS_LISTEN}" ]; then
    DAEMON_ARGS+=("-wss-listen" "${WSS_LISTEN}")
  fi
  if [ -n "${RELAY_URL}" ]; then
    DAEMON_ARGS+=("-relay-url" "${RELAY_URL}")
  fi
  if [ -n "${RELAY_KEY}" ]; then
    DAEMON_ARGS+=("-relay-key" "${RELAY_KEY}")
  fi

  echo "[debug] Starting skeind (home=${HOME_DIR}) ..."
  "${DAEMON_BIN}" "${DAEMON_ARGS[@]}" &
  DAEMON_PID=$!
  SPAWNED_DAEMON=1

  READY=0
  DAEMON_HEALTH=""
  i=0
  while [ "${i}" -lt 100 ]; do
    if ! kill -0 "${DAEMON_PID}" 2>/dev/null; then
      echo "Error: skeind exited prematurely" >&2
      exit 1
    fi
    if DAEMON_HEALTH="$(daemon_healthz_url "${ENDPOINT_FILE}" 2>/dev/null)" && probe_healthz "${DAEMON_HEALTH}"; then
      READY=1
      break
    fi
    sleep 0.1
    i=$((i + 1))
  done
  if [ "${READY}" -ne 1 ]; then
    echo "Error: timed out waiting for skeind in ${HOME_DIR}" >&2
    exit 1
  fi
  echo "[debug] skeind ready (${DAEMON_HEALTH}, PID ${DAEMON_PID})"
fi

if [ -n "${FRAME_STATS}" ]; then
  export MYGO_FRAME_STATS="${FRAME_STATS}"
else
  unset MYGO_FRAME_STATS || true
fi
if [ "${CPU_ONLY}" -eq 1 ]; then
  export MYGO_GPU="0"
fi
if [ "${AUTOMATION}" -eq 1 ]; then
  SOCK_PATH="${AUTOMATION_SOCKET:-/tmp/skein-dev.sock}"
  rm -f "${SOCK_PATH}" || true
  export MYGO_AUTOMATION="${SOCK_PATH}"
  SOCK_CLEANUP="${SOCK_PATH}"
  echo "[debug] mygo-automation socket: ${SOCK_PATH}"
fi

DESKTOP_ARGS=("-home" "${HOME_DIR}")
if [ -n "${LOCALE}" ]; then
  DESKTOP_ARGS+=("-locale" "${LOCALE}")
fi
if [ "${AUTOCLOSE_MS}" -gt 0 ]; then
  DESKTOP_ARGS+=("-autoclose-ms" "${AUTOCLOSE_MS}")
fi

echo "[debug] Launching skein desktop (home=${HOME_DIR}, frame_stats='${FRAME_STATS}') ..."
"${DESKTOP_BIN}" "${DESKTOP_ARGS[@]}"
