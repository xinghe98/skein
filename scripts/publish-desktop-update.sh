#!/usr/bin/env bash
set -euo pipefail

# Native macOS / Linux cross-platform Desktop (GUI + skeind) release builder,
# local self-update publisher, optional remote Linux daemon + LAN Web OTA
# distributor, and optional iOS TestFlight launcher for skein.
#
# Zero PowerShell / zero WebView dependencies: uses Go (CGO_ENABLED=0),
# cmd/skein-pack, python3 (JSON merging), and native macOS hdiutil/sips/iconutil
# when running on macOS.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
MYGO_JSON="${REPO_ROOT}/apps/desktop/mygo.json"

export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:${HOME}/go/bin:${PATH}"
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

TARGETS="windows/amd64,darwin/arm64,linux/amd64"
HOME_DIR=""
UPDATES_DIR=""
DIST_DIR="${REPO_ROOT}/dist"
VERSION_NAME=""
VERSION_CODE=""
NOTES=""
INSTALL_LOCAL=0
SKIP_DMG=0
SKIP_NOTIFY=0
SKIP_LOCAL_PUBLISH=0
MACOS_SIGN_IDENTITY="${SKEIN_MACOS_SIGN_IDENTITY:-}"
REMOTE_TARGET=""
SSH_PORT=""
SSH_KEY=""
REMOTE_HOME="~/.skein"
REMOTE_UPDATES_DIR=""
REMOTE_SKEIND_BIN="~/.local/bin/skeind"
SKIP_REMOTE_DAEMON=0
SKIP_WEB_OTA=0
WEB_OTA_DIR="~/skein-ota"
WEB_OTA_PORT="8091"
WEB_OTA_URL=""
WEB_OTA_KEEP_HISTORY="5"
IOS_URL=""
WITH_IOS_TESTFLIGHT=0
IOS_INTERNAL_ONLY=0

usage() {
  cat <<'EOF'
Usage: scripts/publish-desktop-update.sh [options]

Build & Local Publish Options:
  --targets <list>         Comma-separated targets (default: windows/amd64,darwin/arm64,linux/amd64)
                           Supported: windows/amd64, darwin/arm64, darwin/amd64, linux/amd64
  --version <semver>       Override version_name (default: apps/desktop/mygo.json version)
  --version-code <int>     Override monotonic integer version_code
  --notes <text>           Release notes (default: latest git commit subject)
  --home <dir>             Local skein home dir (default: $SKEIN_HOME or ~/.skein)
  --updates-dir <dir>      Local updates dir (default: <home>/updates)
  --dist-dir <dir>         Output dir for macOS .dmg / .app tarballs (default: ./dist)
  --install-local          Atomically install native build into /Applications/skein.app (macOS)
  --sign-identity <id>     macOS codesign identity (default: $SKEIN_MACOS_SIGN_IDENTITY or auto-detect
                           Developer ID Application -> Apple Development -> Skein cert; '-' for ad-hoc)
  --skip-dmg               Skip packaging macOS .app tarball and native .dmg
  --skip-local-publish     Stage into a temp dir instead of writing local ~/.skein/updates
  --skip-notify            Skip triggering local/remote 'skeind updates refresh'

Remote Linux Daemon & LAN Web OTA Options:
  --remote <user@host>     Push to remote Linux host (e.g. lcg@192.168.31.9)
  --ssh-port <port>        Optional SSH port
  --ssh-key <path>         Optional SSH identity key path
  --remote-home <dir>      Remote skein home (default: ~/.skein)
  --remote-updates-dir <d> Remote updates dir (default: <remote-home>/updates)
  --remote-skeind-bin <p>  Remote skeind binary path (default: ~/.local/bin/skeind)
  --skip-remote-daemon     Do not upgrade/restart remote Linux skeind binary
  --skip-web-ota           Do not sync LAN Web OTA portal (~/skein-ota/www)
  --web-ota-dir <dir>      Remote Web OTA root dir (default: ~/skein-ota)
  --web-ota-port <port>    Remote Web OTA HTTP port (default: 8091)
  --web-ota-url <url>      Public/LAN base URL written to version.json
  --ios-url <url>          Optional iOS TestFlight/external link to attach in version.json

Optional iOS TestFlight Chaining (macOS only):
  --with-ios-testflight    Also invoke scripts/publish-ios-testflight.sh after desktop publish
  --ios-internal-only      Pass --internal-only to scripts/publish-ios-testflight.sh
  -h, --help               Show this help message

Examples:
  ./scripts/publish-desktop-update.sh --install-local
  ./scripts/publish-desktop-update.sh --remote lcg@192.168.31.9 --install-local
  ./scripts/publish-desktop-update.sh --remote lcg@192.168.31.9 --with-ios-testflight --ios-internal-only
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --targets) TARGETS="$2"; shift 2 ;;
    --version) VERSION_NAME="$2"; shift 2 ;;
    --version-code) VERSION_CODE="$2"; shift 2 ;;
    --notes) NOTES="$2"; shift 2 ;;
    --home) HOME_DIR="$2"; shift 2 ;;
    --updates-dir) UPDATES_DIR="$2"; shift 2 ;;
    --dist-dir) DIST_DIR="$2"; shift 2 ;;
    --install-local) INSTALL_LOCAL=1; shift ;;
    --sign-identity) MACOS_SIGN_IDENTITY="$2"; shift 2 ;;
    --skip-dmg) SKIP_DMG=1; shift ;;
    --skip-notify) SKIP_NOTIFY=1; shift ;;
    --skip-local-publish) SKIP_LOCAL_PUBLISH=1; shift ;;
    --remote) REMOTE_TARGET="$2"; shift 2 ;;
    --ssh-port) SSH_PORT="$2"; shift 2 ;;
    --ssh-key) SSH_KEY="$2"; shift 2 ;;
    --remote-home) REMOTE_HOME="$2"; shift 2 ;;
    --remote-updates-dir) REMOTE_UPDATES_DIR="$2"; shift 2 ;;
    --remote-skeind-bin) REMOTE_SKEIND_BIN="$2"; shift 2 ;;
    --skip-remote-daemon) SKIP_REMOTE_DAEMON=1; shift ;;
    --skip-web-ota) SKIP_WEB_OTA=1; shift ;;
    --web-ota-dir) WEB_OTA_DIR="$2"; shift 2 ;;
    --web-ota-port) WEB_OTA_PORT="$2"; shift 2 ;;
    --web-ota-url) WEB_OTA_URL="$2"; shift 2 ;;
    --ios-url) IOS_URL="$2"; shift 2 ;;
    --with-ios-testflight) WITH_IOS_TESTFLIGHT=1; shift ;;
    --ios-internal-only) IOS_INTERNAL_ONLY=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Error: unknown option '$1'" >&2; usage >&2; exit 2 ;;
  esac
done

command -v go >/dev/null 2>&1 || { echo "Error: 'go' not found on PATH." >&2; exit 1; }
command -v python3 >/dev/null 2>&1 || { echo "Error: 'python3' not found on PATH." >&2; exit 1; }

if [ "${SKIP_LOCAL_PUBLISH}" -eq 1 ] && [ -z "${REMOTE_TARGET}" ] && [ "${INSTALL_LOCAL}" -eq 0 ]; then
  echo "Error: --skip-local-publish requires --remote or --install-local." >&2
  exit 2
fi

if [ -z "${VERSION_NAME}" ]; then
  VERSION_NAME="$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["version"])' "${MYGO_JSON}")"
fi
SAFE_VERSION="$(printf '%s' "${VERSION_NAME}" | tr -cs 'A-Za-z0-9._-' '-' | sed 's/^[.-]*//;s/[.-]*$//')"
[ -n "${SAFE_VERSION}" ] || SAFE_VERSION="0.1.0"

GIT_COMMIT="$(git -C "${REPO_ROOT}" rev-parse --short=7 HEAD 2>/dev/null || true)"
if [ -z "${NOTES}" ]; then
  NOTES="$(git -C "${REPO_ROOT}" log -1 --pretty=%s 2>/dev/null || true)"
fi

if [ -z "${HOME_DIR}" ]; then
  HOME_DIR="${SKEIN_HOME:-${HOME}/.skein}"
fi

WORK_TMP="$(mktemp -d)"
cleanup() { rm -rf "${WORK_TMP}"; }
trap cleanup EXIT

if [ "${SKIP_LOCAL_PUBLISH}" -eq 1 ]; then
  RESOLVED_UPDATES_DIR="${WORK_TMP}/updates"
elif [ -n "${UPDATES_DIR}" ]; then
  RESOLVED_UPDATES_DIR="${UPDATES_DIR}"
else
  RESOLVED_UPDATES_DIR="${HOME_DIR}/updates"
fi
mkdir -p "${RESOLVED_UPDATES_DIR}" "${DIST_DIR}"

# Compute monotonic integer version_code (matches publish-desktop-update.ps1 & publish-all-updates.ps1)
if [ -z "${VERSION_CODE}" ]; then
  VERSION_CODE="$(python3 - "${RESOLVED_UPDATES_DIR}/manifest.json" <<'PY'
import json, os, sys, time
max_code = 0
p = sys.argv[1]
if os.path.isfile(p):
    try:
        doc = json.load(open(p, encoding="utf-8"))
        for rel in (doc.get("releases") or {}).values():
            vc = int(rel.get("version_code") or 0)
            if vc > max_code:
                max_code = vc
    except Exception:
        pass
candidate = int(time.time()) - 1700000000
if candidate < 1:
    candidate = 1
if candidate <= max_code:
    candidate = max_code + 1
print(candidate)
PY
)"
fi

HOST_OS="$(uname -s)"
HOST_ARCH="$(uname -m)"
echo "==> Skein Desktop Publish (v${VERSION_NAME}, code=${VERSION_CODE}, commit=${GIT_COMMIT:-none}, host=${HOST_OS}/${HOST_ARCH})"

BUILT_RELEASES_JSON="${WORK_TMP}/built_releases.json"
printf '{}' > "${BUILT_RELEASES_JSON}"
BUILT_DMGS_JSON="${WORK_TMP}/built_dmgs.json"
printf '{}' > "${BUILT_DMGS_JSON}"

LINUX_STAGED_DAEMON=""
LOCAL_MAC_APP_BUNDLE=""
LAST_MAC_APP_BUNDLE=""
RESOLVED_MACOS_SIGN_ID=""
RESOLVED_MACOS_SIGN_LABEL=""
MACOS_SIGN_RESOLVED=0

resolve_macos_sign_identity() {
  if [ "${MACOS_SIGN_RESOLVED}" -eq 1 ]; then
    return 0
  fi
  MACOS_SIGN_RESOLVED=1

  if [ "${HOST_OS}" != "Darwin" ] || ! command -v codesign >/dev/null 2>&1; then
    RESOLVED_MACOS_SIGN_ID=""
    RESOLVED_MACOS_SIGN_LABEL=""
    return 0
  fi

  local requested="${MACOS_SIGN_IDENTITY}"
  if [ "${requested}" = "-" ] || [ "${requested}" = "adhoc" ] || [ "${requested}" = "ad-hoc" ]; then
    RESOLVED_MACOS_SIGN_ID="-"
    RESOLVED_MACOS_SIGN_LABEL="ad-hoc (-)"
    echo "Warning: ad-hoc macOS code signing explicitly requested ('-'). macOS TCC permissions may prompt again after updates." >&2
    return 0
  fi

  if [ -n "${requested}" ]; then
    RESOLVED_MACOS_SIGN_ID="${requested}"
    RESOLVED_MACOS_SIGN_LABEL="${requested}"
    echo "==> Using explicit macOS signing identity: ${RESOLVED_MACOS_SIGN_LABEL}"
    return 0
  fi

  local identities_out=""
  if command -v security >/dev/null 2>&1; then
    identities_out="$(security find-identity -v -p codesigning 2>/dev/null || true)"
  fi

  local resolved_line=""
  resolved_line="$(python3 - "${identities_out}" <<'PY'
import re, sys

raw = sys.argv[1]
entries = []
for line in raw.splitlines():
    m = re.match(r'^\s*\d+\)\s+([0-9A-Fa-f]{40})\s+"([^"]+)"', line)
    if m:
        entries.append((m.group(1).upper(), m.group(2)))

def is_disallowed_dist(name: str) -> bool:
    low = name.lower()
    return (
        low.startswith("apple distribution:")
        or low.startswith("iphone distribution:")
        or low.startswith("3rd party mac developer")
        or low.startswith("mac installer distribution:")
    )

candidates = [(h, n) for (h, n) in entries if not is_disallowed_dist(n)]

for prefix in ("Developer ID Application:", "Apple Development:"):
    for h, n in candidates:
        if n.startswith(prefix):
            print(f"{h}\t{n}")
            sys.exit(0)

for h, n in candidates:
    if "skein" in n.lower():
        print(f"{h}\t{n}")
        sys.exit(0)
PY
)"

  if [ -n "${resolved_line}" ]; then
    RESOLVED_MACOS_SIGN_ID="$(printf '%s' "${resolved_line}" | cut -f1)"
    RESOLVED_MACOS_SIGN_LABEL="$(printf '%s' "${resolved_line}" | cut -f2-)"
    echo "==> Auto-selected macOS signing identity: ${RESOLVED_MACOS_SIGN_LABEL} (${RESOLVED_MACOS_SIGN_ID:0:12}...)"
  else
    RESOLVED_MACOS_SIGN_ID="-"
    RESOLVED_MACOS_SIGN_LABEL="ad-hoc (-)"
    echo "Warning: no stable macOS code-signing identity (Developer ID Application / Apple Development / Skein) found in Keychain; falling back to ad-hoc ('-'). macOS TCC permissions may prompt again after updates." >&2
  fi
}

build_icns_from_png() {
  local src_png="$1"
  local out_icns="$2"
  local iconset="${WORK_TMP}/AppIcon.iconset"
  rm -rf "${iconset}"
  mkdir -p "${iconset}"
  for sz in 16 32 128 256 512; do
    sips -z "${sz}" "${sz}" "${src_png}" --out "${iconset}/icon_${sz}x${sz}.png" >/dev/null 2>&1
    local sz2=$((sz * 2))
    sips -z "${sz2}" "${sz2}" "${src_png}" --out "${iconset}/icon_${sz}x${sz}@2x.png" >/dev/null 2>&1
  done
  iconutil -c icns "${iconset}" -o "${out_icns}"
}

build_macos_bundle_and_dmg() {
  local arch="$1"
  local gui_bin="$2"
  local daemon_bin="$3"

  local bundle_stage="${WORK_TMP}/mac-bundle-${arch}"
  local app_dir="${bundle_stage}/skein.app"
  rm -rf "${bundle_stage}"
  mkdir -p "${app_dir}/Contents/MacOS" "${app_dir}/Contents/Resources"

  cp -p "${gui_bin}" "${app_dir}/Contents/MacOS/skein"
  cp -p "${daemon_bin}" "${app_dir}/Contents/Resources/skeind"
  chmod 755 "${app_dir}/Contents/MacOS/skein" "${app_dir}/Contents/Resources/skeind"

  # Prepare AppIcon.icns (prefer repo icon-macos.png -> icon.png -> existing /Applications icon)
  local icns_dst="${app_dir}/Contents/Resources/AppIcon.icns"
  local icon_src=""
  if [ -f "${REPO_ROOT}/apps/desktop/resources/icon-macos.png" ]; then
    icon_src="${REPO_ROOT}/apps/desktop/resources/icon-macos.png"
  elif [ -f "${REPO_ROOT}/apps/desktop/resources/icon.png" ]; then
    icon_src="${REPO_ROOT}/apps/desktop/resources/icon.png"
  fi
  if [ -n "${icon_src}" ] && command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
    build_icns_from_png "${icon_src}" "${icns_dst}"
  elif [ -f "/Applications/skein.app/Contents/Resources/AppIcon.icns" ]; then
    cp -p "/Applications/skein.app/Contents/Resources/AppIcon.icns" "${icns_dst}"
  fi

  cat > "${app_dir}/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleDevelopmentRegion</key>
	<string>en-US</string>
	<key>CFBundleDisplayName</key>
	<string>skein</string>
	<key>CFBundleExecutable</key>
	<string>skein</string>
	<key>CFBundleIconFile</key>
	<string>AppIcon.icns</string>
	<key>CFBundleIdentifier</key>
	<string>io.github.xinghe98.skein</string>
	<key>CFBundleInfoDictionaryVersion</key>
	<string>6.0</string>
	<key>CFBundleLocalizations</key>
	<array>
		<string>en-US</string>
		<string>zh-Hans</string>
	</array>
	<key>CFBundleName</key>
	<string>skein</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>${VERSION_NAME}</string>
	<key>CFBundleVersion</key>
	<string>${VERSION_NAME}</string>
	<key>LSMinimumSystemVersion</key>
	<string>13.0</string>
	<key>NSHighResolutionCapable</key>
	<true/>
	<key>NSPrincipalClass</key>
	<string>NSApplication</string>
	<key>NSSupportsAutomaticGraphicsSwitching</key>
	<true/>
</dict>
</plist>
PLIST

  # Ensure writable 0755/0644 permissions across the entire .app bundle so users can always self-update.
  find "${app_dir}" -type d -exec chmod 755 {} +
  find "${app_dir}" -type f -exec chmod 644 {} +
  chmod 755 "${app_dir}/Contents/MacOS/skein" "${app_dir}/Contents/Resources/skeind"

  if [ "${HOST_OS}" = "Darwin" ] && command -v codesign >/dev/null 2>&1; then
    resolve_macos_sign_identity
    echo "==> [macos-bundle-${arch}] Signing skein.app with '${RESOLVED_MACOS_SIGN_LABEL}'..."
    codesign --force --sign "${RESOLVED_MACOS_SIGN_ID}" \
      --identifier "io.github.xinghe98.skein.skeind" \
      "${app_dir}/Contents/Resources/skeind"
    codesign --force --sign "${RESOLVED_MACOS_SIGN_ID}" \
      --identifier "io.github.xinghe98.skein" \
      "${app_dir}"
    if [ -d "${app_dir}/Contents/_CodeSignature" ]; then
      chmod 755 "${app_dir}/Contents/_CodeSignature"
      find "${app_dir}/Contents/_CodeSignature" -type f -exec chmod 644 {} +
    fi
    codesign --verify --deep --strict "${app_dir}"
    local req_summary=""
    req_summary="$(codesign -d -r- "${app_dir}" 2>&1 | grep -m1 '^designated =>' || true)"
    echo "  [OK] Signed & verified skein.app (${req_summary:-verified})"
  fi

  LAST_MAC_APP_BUNDLE="${app_dir}"

  # Keep native host arch bundle path for optional --install-local
  if { [ "${HOST_ARCH}" = "arm64" ] && [ "${arch}" = "arm64" ]; } || \
     { [ "${HOST_ARCH}" = "x86_64" ] && [ "${arch}" = "amd64" ]; }; then
    LOCAL_MAC_APP_BUNDLE="${app_dir}"
  fi

  if [ "${SKIP_DMG}" -eq 1 ]; then
    return 0
  fi

  # Pack .app bundle tarball (compatible with publish-web-ota.ps1)
  local app_tar="${DIST_DIR}/skein-macos-${arch}-app-${SAFE_VERSION}.tar.gz"
  tar -czf "${app_tar}.tmp" -C "${bundle_stage}" "skein.app"
  mv -f "${app_tar}.tmp" "${app_tar}"

  # Build native UDZO .dmg on macOS using hdiutil (preserves 0755/0644 permissions cleanly!)
  if [ "${HOST_OS}" = "Darwin" ] && command -v hdiutil >/dev/null 2>&1; then
    local dmg_stage="${WORK_TMP}/dmg-stage-${arch}"
    rm -rf "${dmg_stage}"
    mkdir -p "${dmg_stage}"
    cp -Rp "${app_dir}" "${dmg_stage}/skein.app"
    ln -s /Applications "${dmg_stage}/Applications"

    local dmg_name="skein-${SAFE_VERSION}-${arch}.dmg"
    local dmg_path="${DIST_DIR}/${dmg_name}"
    local dmg_tmp="${WORK_TMP}/${dmg_name}"
    rm -f "${dmg_tmp}"
    echo "==> [macos-dmg-${arch}] Creating native UDZO DMG '${dmg_name}' via hdiutil..."
    hdiutil create -volname "Skein" -srcfolder "${dmg_stage}" -ov -format UDZO "${dmg_tmp}" >/dev/null
    chmod 644 "${dmg_tmp}"
    mv -f "${dmg_tmp}" "${dmg_path}"

    local dmg_sha dmg_size built_at
    dmg_sha="$(shasum -a 256 "${dmg_path}" | awk '{print $1}')"
    dmg_size="$(stat -f%z "${dmg_path}")"
    built_at="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"

    python3 - "${BUILT_DMGS_JSON}" "macos-dmg-${arch}" "${VERSION_NAME}" "${VERSION_CODE}" "${dmg_name}" "${dmg_path}" "${dmg_size}" "${dmg_sha}" "${GIT_COMMIT}" "${built_at}" "${NOTES}" <<'PY'
import json, sys
p, tk, ver, vc, fname, fpath, sz, sha, commit, built_at, notes = sys.argv[1:]
doc = json.load(open(p, encoding="utf-8"))
doc[tk] = {
    "target": tk,
    "release_id": f"{tk}-release-{vc}-{sha[:12]}",
    "version_name": ver,
    "version_code": int(vc),
    "file_name": fname,
    "local_path": fpath,
    "rel_path": f"releases/{fname}",
    "external_url": "",
    "size_bytes": int(sz),
    "sha256": sha,
    "git_commit": commit,
    "built_at": built_at,
    "notes": notes,
}
json.dump(doc, open(p, "w", encoding="utf-8"), indent=2)
PY
    echo "  [OK] macos-dmg-${arch} -> ${dmg_path} ($((dmg_size / 1048576)) MB, sha256=${dmg_sha:0:12}...)"
  fi
}

# -----------------------------------------------------------------------------
# 1. Cross-compile & pack each requested desktop target
# -----------------------------------------------------------------------------
IFS=',' read -r -a TARGET_ARR <<< "${TARGETS}"
for raw_t in "${TARGET_ARR[@]}"; do
  t="$(printf '%s' "${raw_t}" | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')"
  [ -n "${t}" ] || continue

  case "${t}" in
    windows/amd64|desktop-windows-amd64)
      t_os="windows"; t_arch="amd64"; t_key="desktop-windows-amd64"; t_fmt="zip"; t_ext=".zip"; gui_name="skein.exe"; daemon_name="skeind.exe"; extra_ld="-H=windowsgui" ;;
    darwin/arm64|desktop-darwin-arm64)
      t_os="darwin"; t_arch="arm64"; t_key="desktop-darwin-arm64"; t_fmt="tar.gz"; t_ext=".tar.gz"; gui_name="skein"; daemon_name="skeind"; extra_ld="" ;;
    darwin/amd64|desktop-darwin-amd64)
      t_os="darwin"; t_arch="amd64"; t_key="desktop-darwin-amd64"; t_fmt="tar.gz"; t_ext=".tar.gz"; gui_name="skein"; daemon_name="skeind"; extra_ld="" ;;
    linux/amd64|desktop-linux-amd64)
      t_os="linux"; t_arch="amd64"; t_key="desktop-linux-amd64"; t_fmt="tar.gz"; t_ext=".tar.gz"; gui_name="skein"; daemon_name="skeind"; extra_ld="" ;;
    *)
      echo "Error: unsupported target '${raw_t}' (expected windows/amd64, darwin/arm64, darwin/amd64, linux/amd64)" >&2
      exit 2
      ;;
  esac

  stage="${WORK_TMP}/stage-${t_key}"
  mkdir -p "${stage}"
  staged_daemon="${stage}/${daemon_name}"
  staged_gui="${stage}/${gui_name}"

  echo "==> [${t_key}] Building ./cmd/skeind & ./apps/desktop (GOOS=${t_os} GOARCH=${t_arch} CGO_ENABLED=0)..."
  (
    cd "${REPO_ROOT}"
    CGO_ENABLED=0 GOOS="${t_os}" GOARCH="${t_arch}" go build -trimpath -ldflags="-s -w" -o "${staged_daemon}" ./cmd/skeind
    gui_ld="-s -w ${extra_ld} -X github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppBuildCode=${VERSION_CODE}"
    if [ -n "${GIT_COMMIT}" ]; then
      gui_ld="${gui_ld} -X github.com/xinghe98/skein/apps/desktop/internal/gui.desktopAppGitCommit=${GIT_COMMIT}"
    fi
    CGO_ENABLED=0 GOOS="${t_os}" GOARCH="${t_arch}" go build -trimpath -ldflags="${gui_ld}" -o "${staged_gui}" ./apps/desktop
  )

  if [ "${t_os}" != "windows" ]; then
    chmod 755 "${staged_daemon}" "${staged_gui}"
  fi
  if [ "${t_key}" = "desktop-linux-amd64" ]; then
    LINUX_STAGED_DAEMON="${staged_daemon}"
  fi

  LAST_MAC_APP_BUNDLE=""
  if [ "${t_os}" = "darwin" ]; then
    build_macos_bundle_and_dmg "${t_arch}" "${staged_gui}" "${staged_daemon}"
  fi

  archive_name="skein-${t_key}-${SAFE_VERSION}-${VERSION_CODE}${t_ext}"
  archive_out="${RESOLVED_UPDATES_DIR}/${archive_name}"
  echo "==> [${t_key}] Packing '${archive_name}' via cmd/skein-pack..."
  pack_args=()
  if [ "${t_os}" = "darwin" ] && [ -n "${LAST_MAC_APP_BUNDLE}" ] && [ -d "${LAST_MAC_APP_BUNDLE}" ]; then
    pack_args+=(
      -file "${gui_name}=${LAST_MAC_APP_BUNDLE}/Contents/MacOS/skein"
      -file "${daemon_name}=${LAST_MAC_APP_BUNDLE}/Contents/Resources/skeind"
      -file "Info.plist=${LAST_MAC_APP_BUNDLE}/Contents/Info.plist"
    )
    if [ -f "${LAST_MAC_APP_BUNDLE}/Contents/_CodeSignature/CodeResources" ]; then
      pack_args+=(-file "CodeResources=${LAST_MAC_APP_BUNDLE}/Contents/_CodeSignature/CodeResources")
    fi
    if [ -f "${LAST_MAC_APP_BUNDLE}/Contents/Resources/AppIcon.icns" ]; then
      pack_args+=(-file "AppIcon.icns=${LAST_MAC_APP_BUNDLE}/Contents/Resources/AppIcon.icns")
    fi
  else
    pack_args+=(
      -file "${gui_name}=${staged_gui}"
      -file "${daemon_name}=${staged_daemon}"
    )
  fi
  pack_json="$(cd "${REPO_ROOT}" && CGO_ENABLED=0 go run ./cmd/skein-pack -format "${t_fmt}" -out "${archive_out}" ${pack_args[@]+"${pack_args[@]}"})"

  built_at="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
  python3 - "${BUILT_RELEASES_JSON}" "${t_key}" "${VERSION_NAME}" "${VERSION_CODE}" "${archive_name}" "${pack_json}" "${GIT_COMMIT}" "${built_at}" "${NOTES}" <<'PY'
import json, sys
out_path, tk, ver, vc, fname, pack_raw, commit, built_at, notes = sys.argv[1:]
pack = json.loads(pack_raw)
sha = pack["sha256"].strip().lower()
sz = int(pack["size_bytes"])
doc = json.load(open(out_path, encoding="utf-8"))
doc[tk] = {
    "target": tk,
    "channel": "release",
    "release_id": f"{tk}-release-{vc}-{sha[:12]}",
    "version_name": ver,
    "version_code": int(vc),
    "file_name": fname,
    "size_bytes": sz,
    "sha256": sha,
    "git_commit": commit,
    "built_at": built_at,
    "notes": notes,
    "source": "daemon",
}
json.dump(doc, open(out_path, "w", encoding="utf-8"), indent=2)
print(f"  [OK] {tk} -> {fname} ({sz / 1048576:.2f} MB, sha256={sha[:12]}...)")
PY

  # Prune stale local archives per target (keep newest 2, never deleting new file)
  python3 - "${RESOLVED_UPDATES_DIR}" "skein-${t_key}-" "${archive_name}" <<'PY'
import os, sys
d, prefix, keep = sys.argv[1:]
matches = []
for name in os.listdir(d):
    if not name.startswith(prefix): continue
    if not (name.endswith(".zip") or name.endswith(".tar.gz")): continue
    full = os.path.join(d, name)
    if os.path.isfile(full):
        matches.append((name == keep, os.path.getmtime(full), name, full))
matches.sort(reverse=True)
for _, _, name, full in matches[2:]:
    if name != keep:
        try: os.remove(full)
        except OSError: pass
PY
done

# -----------------------------------------------------------------------------
# 2. Atomically merge local <UpdatesDir>/manifest.json
# -----------------------------------------------------------------------------
LOCAL_MANIFEST="${RESOLVED_UPDATES_DIR}/manifest.json"
python3 - "${LOCAL_MANIFEST}" "${BUILT_RELEASES_JSON}" <<'PY'
import datetime, json, os, sys
manifest_path, built_path = sys.argv[1:]
built = json.load(open(built_path, encoding="utf-8"))
releases = {}
if os.path.isfile(manifest_path):
    try:
        old = json.load(open(manifest_path, encoding="utf-8"))
        if isinstance(old.get("releases"), dict):
            releases.update(old["releases"])
    except Exception:
        pass
releases.update(built)
out = {
    "schema_version": 1,
    "updated_at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "releases": dict(sorted(releases.items())),
}
tmp = manifest_path + ".tmp"
with open(tmp, "w", encoding="utf-8", newline="\n") as f:
    json.dump(out, f, indent=2, ensure_ascii=False)
    f.write("\n")
os.replace(tmp, manifest_path)
PY
echo "==> Wrote local manifest: ${LOCAL_MANIFEST}"

# -----------------------------------------------------------------------------
# 3. Optional local macOS atomic install into /Applications/skein.app
# -----------------------------------------------------------------------------
if [ "${INSTALL_LOCAL}" -eq 1 ]; then
  if [ "${HOST_OS}" != "Darwin" ]; then
    echo "Warning: --install-local is only automated for macOS /Applications/skein.app." >&2
  elif [ -z "${LOCAL_MAC_APP_BUNDLE}" ] || [ ! -d "${LOCAL_MAC_APP_BUNDLE}" ]; then
    echo "Warning: no macOS bundle built for host arch '${HOST_ARCH}'; skipping --install-local." >&2
  else
    echo "==> Installing freshly built skein + skeind atomically into /Applications/skein.app..."
    if [ -d "/Applications/skein.app" ]; then
      chmod -R u+w /Applications/skein.app
      mkdir -p /Applications/skein.app/Contents/MacOS /Applications/skein.app/Contents/Resources
      cp -p "${LOCAL_MAC_APP_BUNDLE}/Contents/Resources/skeind" /Applications/skein.app/Contents/Resources/.skeind.new
      mv -f /Applications/skein.app/Contents/Resources/.skeind.new /Applications/skein.app/Contents/Resources/skeind
      cp -p "${LOCAL_MAC_APP_BUNDLE}/Contents/MacOS/skein" /Applications/skein.app/Contents/MacOS/.skein.new
      mv -f /Applications/skein.app/Contents/MacOS/.skein.new /Applications/skein.app/Contents/MacOS/skein
      cp -p "${LOCAL_MAC_APP_BUNDLE}/Contents/Info.plist" /Applications/skein.app/Contents/.Info.plist.new
      mv -f /Applications/skein.app/Contents/.Info.plist.new /Applications/skein.app/Contents/Info.plist
      if [ -f "${LOCAL_MAC_APP_BUNDLE}/Contents/Resources/AppIcon.icns" ]; then
        cp -p "${LOCAL_MAC_APP_BUNDLE}/Contents/Resources/AppIcon.icns" /Applications/skein.app/Contents/Resources/.AppIcon.icns.new
        mv -f /Applications/skein.app/Contents/Resources/.AppIcon.icns.new /Applications/skein.app/Contents/Resources/AppIcon.icns
      fi
      if [ -f "${LOCAL_MAC_APP_BUNDLE}/Contents/_CodeSignature/CodeResources" ]; then
        mkdir -p /Applications/skein.app/Contents/_CodeSignature
        chmod 755 /Applications/skein.app/Contents/_CodeSignature
        cp -p "${LOCAL_MAC_APP_BUNDLE}/Contents/_CodeSignature/CodeResources" /Applications/skein.app/Contents/_CodeSignature/.CodeResources.new
        mv -f /Applications/skein.app/Contents/_CodeSignature/.CodeResources.new /Applications/skein.app/Contents/_CodeSignature/CodeResources
        chmod 644 /Applications/skein.app/Contents/_CodeSignature/CodeResources
      else
        rm -rf /Applications/skein.app/Contents/_CodeSignature
      fi
    else
      cp -Rp "${LOCAL_MAC_APP_BUNDLE}" /Applications/skein.app
    fi
    if command -v codesign >/dev/null 2>&1; then
      codesign --verify --deep --strict /Applications/skein.app
      local_req="$(codesign -d -r- /Applications/skein.app 2>&1 | grep -m1 '^designated =>' || true)"
      echo "  [OK] Verified /Applications/skein.app code signature (${local_req:-verified})"
    fi
    echo "  [OK] Installed v${VERSION_NAME} into /Applications/skein.app (quit & reopen Skein if currently running)."
  fi
fi

# Notify local running skeind (best-effort)
if [ "${SKIP_NOTIFY}" -eq 0 ] && [ "${SKIP_LOCAL_PUBLISH}" -eq 0 ] && [ -f "${HOME_DIR}/daemon.json" ]; then
  if [ -x "/Applications/skein.app/Contents/Resources/skeind" ]; then
    /Applications/skein.app/Contents/Resources/skeind updates refresh -home "${HOME_DIR}" >/dev/null 2>&1 || true
  elif command -v skeind >/dev/null 2>&1; then
    skeind updates refresh -home "${HOME_DIR}" >/dev/null 2>&1 || true
  fi
fi

# -----------------------------------------------------------------------------
# 4. Optional Remote Linux Daemon Upgrade + Updates Push + LAN Web OTA Sync
# -----------------------------------------------------------------------------
if [ -n "${REMOTE_TARGET}" ]; then
  SSH_OPTS=(-o BatchMode=no -o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=3)
  SCP_OPTS=(-o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=3)
  if [ -n "${SSH_PORT}" ]; then
    SSH_OPTS+=(-p "${SSH_PORT}")
    SCP_OPTS+=(-P "${SSH_PORT}")
  fi
  if [ -n "${SSH_KEY}" ]; then
    SSH_OPTS+=(-i "${SSH_KEY}")
    SCP_OPTS+=(-i "${SSH_KEY}")
  fi

  echo "==> Probing remote host '${REMOTE_TARGET}' over SSH..."
  REMOTE_USER_HOME="$(ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" 'printf "%s\n" "$HOME"' | tail -n 1 | tr -d '\r')"
  [ -n "${REMOTE_USER_HOME}" ] || { echo "Error: failed resolving remote \$HOME on '${REMOTE_TARGET}'." >&2; exit 1; }

  expand_remote_path() {
    local p="$1"
    case "${p}" in
      "~") printf '%s' "${REMOTE_USER_HOME%/}" ;;
      "~/"*) printf '%s/%s' "${REMOTE_USER_HOME%/}" "${p#"~/"}" ;;
      *) printf '%s' "${p%/}" ;;
    esac
  }

  R_HOME="$(expand_remote_path "${REMOTE_HOME}")"
  R_UPDATES_DIR="${REMOTE_UPDATES_DIR:-${R_HOME}/updates}"
  R_UPDATES_DIR="$(expand_remote_path "${R_UPDATES_DIR}")"
  R_SKEIND_BIN="$(expand_remote_path "${REMOTE_SKEIND_BIN}")"
  R_OTA_DIR="$(expand_remote_path "${WEB_OTA_DIR}")"

  # 4a. Upgrade remote Linux skeind binary
  if [ "${SKIP_REMOTE_DAEMON}" -eq 0 ]; then
    if [ -z "${LINUX_STAGED_DAEMON}" ] || [ ! -f "${LINUX_STAGED_DAEMON}" ]; then
      echo "==> Building linux/amd64 skeind for remote daemon upgrade..."
      LINUX_STAGED_DAEMON="${WORK_TMP}/skeind-linux-amd64"
      (cd "${REPO_ROOT}" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "${LINUX_STAGED_DAEMON}" ./cmd/skeind)
    fi
    echo "==> Upgrading remote skeind at '${REMOTE_TARGET}:${R_SKEIND_BIN}'..."
    ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "mkdir -p -- '$(dirname "${R_SKEIND_BIN}")'"
    scp -q ${SCP_OPTS[@]+"${SCP_OPTS[@]}"} "${LINUX_STAGED_DAEMON}" "${REMOTE_TARGET}:${R_SKEIND_BIN}.new"
    ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "chmod 755 -- '${R_SKEIND_BIN}.new' && mv -f -- '${R_SKEIND_BIN}.new' '${R_SKEIND_BIN}' && (systemctl --user restart skeind 2>/dev/null || true)"
    echo "  [OK] Remote skeind upgraded."
  fi

  # 4b. Upload desktop update archives + merged remote updates/manifest.json
  echo "==> Uploading desktop update archives to '${REMOTE_TARGET}:${R_UPDATES_DIR}'..."
  ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "mkdir -p -- '${R_UPDATES_DIR}'"

  while IFS=$'\t' read -r tk fname; do
    [ -n "${tk}" ] || continue
    scp -q ${SCP_OPTS[@]+"${SCP_OPTS[@]}"} "${RESOLVED_UPDATES_DIR}/${fname}" "${REMOTE_TARGET}:${R_UPDATES_DIR}/${fname}.tmp"
    ssh -n "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "chmod 644 -- '${R_UPDATES_DIR}/${fname}.tmp' && mv -f -- '${R_UPDATES_DIR}/${fname}.tmp' '${R_UPDATES_DIR}/${fname}'"
    echo "  [OK] Uploaded ${fname}"
  done < <(python3 - "${BUILT_RELEASES_JSON}" <<'PY'
import json, sys
for k, v in json.load(open(sys.argv[1], encoding="utf-8")).items():
    print(f"{k}\t{v['file_name']}")
PY
)

  REMOTE_OLD_MANIFEST="${WORK_TMP}/remote_manifest_old.json"
  ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "if [ -f '${R_UPDATES_DIR}/manifest.json' ]; then cat -- '${R_UPDATES_DIR}/manifest.json'; fi" > "${REMOTE_OLD_MANIFEST}" || true
  REMOTE_NEW_MANIFEST="${WORK_TMP}/remote_manifest_new.json"
  python3 - "${REMOTE_OLD_MANIFEST}" "${BUILT_RELEASES_JSON}" "${REMOTE_NEW_MANIFEST}" <<'PY'
import datetime, json, os, sys
old_p, built_p, out_p = sys.argv[1:]
built = json.load(open(built_p, encoding="utf-8"))
releases = {}
if os.path.isfile(old_p) and os.path.getsize(old_p) > 0:
    try:
        old = json.load(open(old_p, encoding="utf-8"))
        if isinstance(old.get("releases"), dict):
            releases.update(old["releases"])
    except Exception:
        pass
releases.update(built)
out = {
    "schema_version": 1,
    "updated_at": datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
    "releases": dict(sorted(releases.items())),
}
with open(out_p, "w", encoding="utf-8", newline="\n") as f:
    json.dump(out, f, indent=2, ensure_ascii=False)
    f.write("\n")
PY
  scp -q ${SCP_OPTS[@]+"${SCP_OPTS[@]}"} "${REMOTE_NEW_MANIFEST}" "${REMOTE_TARGET}:${R_UPDATES_DIR}/manifest.json.tmp"
  ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "chmod 644 -- '${R_UPDATES_DIR}/manifest.json.tmp' && mv -f -- '${R_UPDATES_DIR}/manifest.json.tmp' '${R_UPDATES_DIR}/manifest.json'"

  if [ "${SKIP_NOTIFY}" -eq 0 ]; then
    ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "if [ -x '${R_SKEIND_BIN}' ]; then '${R_SKEIND_BIN}' updates refresh -home '${R_HOME}'; fi" || true
  fi

  # 4c. Sync LAN Web OTA portal (~/skein-ota/www/releases & version.json)
  if [ "${SKIP_WEB_OTA}" -eq 0 ]; then
    R_WWW="${R_OTA_DIR}/www"
    R_REL="${R_WWW}/releases"
    echo "==> Syncing LAN Web OTA portal at '${REMOTE_TARGET}:${R_WWW}'..."
    ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "mkdir -p -- '${R_REL}'"

    # Upload self-update archives & native macOS DMGs into releases/
    while IFS=$'\t' read -r src_path fname; do
      [ -n "${fname}" ] || continue
      scp -q ${SCP_OPTS[@]+"${SCP_OPTS[@]}"} "${src_path}" "${REMOTE_TARGET}:${R_REL}/${fname}.tmp"
      ssh -n "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "chmod 644 -- '${R_REL}/${fname}.tmp' && mv -f -- '${R_REL}/${fname}.tmp' '${R_REL}/${fname}'"
    done < <(python3 - "${RESOLVED_UPDATES_DIR}" "${BUILT_RELEASES_JSON}" "${BUILT_DMGS_JSON}" <<'PY'
import json, os, sys
upd_dir, rel_p, dmg_p = sys.argv[1:]
for v in json.load(open(rel_p)).values():
    print(f"{os.path.join(upd_dir, v['file_name'])}\t{v['file_name']}")
for v in json.load(open(dmg_p)).values():
    print(f"{v['local_path']}\t{v['file_name']}")
PY
)

    REMOTE_OLD_VER="${WORK_TMP}/remote_version_old.json"
    ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "if [ -f '${R_WWW}/version.json' ]; then cat -- '${R_WWW}/version.json'; fi" > "${REMOTE_OLD_VER}" || true
    REMOTE_NEW_VER="${WORK_TMP}/remote_version_new.json"

    BASE_URL="${WEB_OTA_URL%/}"
    if [ -z "${BASE_URL}" ]; then
      host_only="${REMOTE_TARGET##*@}"
      if [ "${WEB_OTA_PORT}" = "80" ]; then
        BASE_URL="http://${host_only}"
      else
        BASE_URL="http://${host_only}:${WEB_OTA_PORT}"
      fi
    fi

    python3 - "${REMOTE_OLD_VER}" "${BUILT_RELEASES_JSON}" "${BUILT_DMGS_JSON}" "${REMOTE_NEW_VER}" "${BASE_URL}" "${VERSION_NAME}" "${GIT_COMMIT}" "${NOTES}" "${WEB_OTA_KEEP_HISTORY}" "${IOS_URL}" <<'PY'
import datetime, json, os, sys
old_p, rel_p, dmg_p, out_p, base_url, ver, commit, notes, keep_hist_s, ios_url = sys.argv[1:]
keep_hist = max(1, int(keep_hist_s))
now_utc = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")

existing = {}
if os.path.isfile(old_p) and os.path.getsize(old_p) > 0:
    try:
        existing = json.load(open(old_p, encoding="utf-8"))
    except Exception:
        existing = {}

platforms = dict(existing.get("platforms") or {})
incoming = {}
for tk, rel in json.load(open(rel_p, encoding="utf-8")).items():
    incoming[tk] = {
        "target": tk,
        "release_id": rel["release_id"],
        "version_name": rel["version_name"],
        "version_code": rel["version_code"],
        "file_name": rel["file_name"],
        "rel_path": f"releases/{rel['file_name']}",
        "external_url": "",
        "size_bytes": rel["size_bytes"],
        "sha256": rel["sha256"],
        "git_commit": rel.get("git_commit", ""),
        "built_at": rel.get("built_at", now_utc),
        "notes": rel.get("notes", ""),
    }
for tk, dmg in json.load(open(dmg_p, encoding="utf-8")).items():
    entry = dict(dmg)
    entry.pop("local_path", None)
    incoming[tk] = entry

if ios_url.strip():
    incoming["ios"] = {
        "target": "ios",
        "release_id": f"ios-external-{ver}",
        "version_name": ver,
        "version_code": 0,
        "file_name": "",
        "rel_path": "",
        "external_url": ios_url.strip(),
        "size_bytes": 0,
        "sha256": "",
        "git_commit": commit,
        "built_at": now_utc,
        "notes": notes or "iOS TestFlight",
    }

platforms.update(incoming)

history = list(existing.get("history") or [])
snap = {
    "version_name": ver,
    "published_at": now_utc,
    "git_commit": commit,
    "notes": notes,
    "files": dict(platforms),
}
history = [h for h in history if h.get("version_name") != ver]
history.insert(0, snap)
history = history[:keep_hist]

doc = {
    "schema_version": 1,
    "updated_at": now_utc,
    "base_url": base_url,
    "latest_version": ver,
    "latest_commit": commit,
    "latest_notes": notes,
    "platforms": platforms,
    "history": history,
}
with open(out_p, "w", encoding="utf-8", newline="\n") as f:
    json.dump(doc, f, indent=2, ensure_ascii=False)
    f.write("\n")
PY
    scp -q ${SCP_OPTS[@]+"${SCP_OPTS[@]}"} "${REMOTE_NEW_VER}" "${REMOTE_TARGET}:${R_WWW}/version.json.tmp"
    ssh "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "chmod 644 -- '${R_WWW}/version.json.tmp' && mv -f -- '${R_WWW}/version.json.tmp' '${R_WWW}/version.json'"

    # Update floating latest-* symlinks for uploaded desktop artifacts
    while IFS=$'\t' read -r link_name target_rel; do
      [ -n "${link_name}" ] || continue
      ssh -n "${SSH_OPTS[@]}" "${REMOTE_TARGET}" "ln -sfn -- '${target_rel}' '${R_WWW}/${link_name}.tmp' && mv -Tf -- '${R_WWW}/${link_name}.tmp' '${R_WWW}/${link_name}'"
    done < <(python3 - "${BUILT_RELEASES_JSON}" "${BUILT_DMGS_JSON}" <<'PY'
import json, sys
link_map = {
    "desktop-windows-amd64": "latest-windows.zip",
    "desktop-darwin-arm64": "latest-macos-arm64.tar.gz",
    "desktop-linux-amd64": "latest-linux-amd64.tar.gz",
    "macos-dmg-arm64": "latest-macos-arm64.dmg",
}
for p in sys.argv[1:]:
    for tk, v in json.load(open(p, encoding="utf-8")).items():
        if tk in link_map and v.get("file_name"):
            print(f"{link_map[tk]}\treleases/{v['file_name']}")
PY
)
    echo "  [OK] Web OTA synced -> ${BASE_URL}/version.json"
  fi
fi

# -----------------------------------------------------------------------------
# 5. Optional iOS TestFlight chaining on macOS
# -----------------------------------------------------------------------------
if [ "${WITH_IOS_TESTFLIGHT}" -eq 1 ]; then
  echo ""
  echo "==> Chaining iOS TestFlight build & upload..."
  ios_args=()
  if [ "${IOS_INTERNAL_ONLY}" -eq 1 ]; then
    ios_args+=(--internal-only)
  fi
  "${SCRIPT_DIR}/publish-ios-testflight.sh" ${ios_args[@]+"${ios_args[@]}"}
fi

echo ""
echo "==> Done! Published v${VERSION_NAME} (code=${VERSION_CODE})."
