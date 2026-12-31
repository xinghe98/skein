#!/usr/bin/env bash
set -euo pipefail

# Local macOS one-command iOS TestFlight builder & uploader for Skein.
# Features:
#   - Content-hash incremental skipping for Go (SkeinCore) and KMP (SkeinShared)
#   - Strict 1024x1024 opaque RGB AppIcon preflight (avoids ITMS-90717)
#   - Zero Xcode GUI clicks: local App Distribution signing + xcrun altool API Key upload
#   - Automatic fallback to xcodebuild cloud-managed signing if local profiles are absent/expired

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
IOS_APP_DIR="${REPO_ROOT}/apps/mobile/iosApp"
MOBILE_DIR="${REPO_ROOT}/apps/mobile"
CACHE_DIR="${REPO_ROOT}/.skein/ios-build-cache"
DIST_DIR="${REPO_ROOT}/dist"
BUILD_TMP="/tmp/skein-ios-release"

PULL_FIRST=0
BUILD_ONLY=0
INTERNAL_ONLY=0
UPLOAD_ONLY_IPA=""
FORCE_GO=0
FORCE_KMP=0
BUILD_NUMBER=""

usage() {
  cat <<'EOF'
Usage: scripts/publish-ios-testflight.sh [options]

Options:
  --pull                     Run 'git pull --ff-only' before building
  --build-only               Build and sign IPA without uploading to TestFlight
  --internal-only            Mark build as TestFlight Internal Testing Only (via xcodebuild -exportArchive)
  --upload-only <ipa_path>   Upload an already-built signed IPA immediately
  --force-go                 Force rebuild of SkeinCore.xcframework (Go)
  --force-kmp                Force rebuild of SkeinShared.xcframework (KMP)
  --force                    Force rebuild of both Go and KMP frameworks
  --build-number <num>       Override CFBundleVersion (default: UTC YYYYMMDDHHMMSS)
  -h, --help                 Show this help message

Local credentials (~/.appstoreconnect/config.env, chmod 600):
  APPLE_TEAM_ID="<YOUR_APPLE_TEAM_ID>"
  ASC_KEY_ID="<YOUR_ASC_KEY_ID>"
  ASC_ISSUER_ID="<your-app-store-connect-issuer-uuid>"
  # Key file expected at: ~/.appstoreconnect/private_keys/AuthKey_<ASC_KEY_ID>.p8
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --pull) PULL_FIRST=1; shift ;;
    --build-only) BUILD_ONLY=1; shift ;;
    --internal-only) INTERNAL_ONLY=1; shift ;;
    --upload-only)
      [ $# -ge 2 ] || { echo "Error: --upload-only requires an IPA path" >&2; exit 2; }
      UPLOAD_ONLY_IPA="$2"
      shift 2
      ;;
    --force-go) FORCE_GO=1; shift ;;
    --force-kmp) FORCE_KMP=1; shift ;;
    --force) FORCE_GO=1; FORCE_KMP=1; shift ;;
    --build-number)
      [ $# -ge 2 ] || { echo "Error: --build-number requires a value" >&2; exit 2; }
      BUILD_NUMBER="$2"
      shift 2
      ;;
    -h|--help) usage; exit 0 ;;
    *) echo "Error: unknown option '$1'" >&2; usage >&2; exit 2 ;;
  esac
done

if [ "$(uname -s)" != "Darwin" ]; then
  echo "Error: iOS TestFlight publishing requires macOS (Darwin)." >&2
  exit 1
fi

# Standard tool paths (Homebrew Apple Silicon + Intel + Go + OpenJDK 17 keg-only)
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:${HOME}/go/bin:${PATH}"
if [ -z "${JAVA_HOME:-}" ]; then
  for cand in \
    "/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home" \
    "/usr/local/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home" \
    "$(/usr/libexec/java_home -v 17 2>/dev/null || true)"; do
    if [ -n "${cand}" ] && [ -x "${cand}/bin/java" ]; then
      export JAVA_HOME="${cand}"
      break
    fi
  done
fi
if [ -n "${JAVA_HOME:-}" ]; then
  export PATH="${JAVA_HOME}/bin:${PATH}"
fi
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"
unset CGO_ENABLED

# Load optional local App Store Connect config (outside Git repo)
ASC_CONFIG_FILE="${HOME}/.appstoreconnect/config.env"
if [ -f "${ASC_CONFIG_FILE}" ]; then
  # shellcheck disable=SC1090
  source "${ASC_CONFIG_FILE}"
fi

# Auto-detect ASC_KEY_ID from ~/.appstoreconnect/private_keys/AuthKey_*.p8 if unset
if [ -z "${ASC_KEY_ID:-}" ] && [ -d "${HOME}/.appstoreconnect/private_keys" ]; then
  mapfile_keys=()
  for f in "${HOME}/.appstoreconnect/private_keys"/AuthKey_*.p8; do
    [ -f "${f}" ] && mapfile_keys+=("${f}")
  done
  if [ "${#mapfile_keys[@]}" -eq 1 ]; then
    base="$(basename "${mapfile_keys[0]}")"
    ASC_KEY_ID="${base#AuthKey_}"
    ASC_KEY_ID="${ASC_KEY_ID%.p8}"
  fi
fi
ASC_KEY_PATH="${ASC_KEY_PATH:-${HOME}/.appstoreconnect/private_keys/AuthKey_${ASC_KEY_ID:-}.p8}"

notify_mac() {
  local title="$1"
  local msg="$2"
  osascript -e "display notification \"${msg}\" with title \"${title}\"" >/dev/null 2>&1 || true
}

require_asc_credentials() {
  local missing=()
  [ -n "${ASC_KEY_ID:-}" ] || missing+=("ASC_KEY_ID")
  [ -n "${ASC_ISSUER_ID:-}" ] || missing+=("ASC_ISSUER_ID")
  if [ -z "${ASC_KEY_PATH:-}" ] || [ ! -f "${ASC_KEY_PATH}" ]; then
    missing+=("AuthKey_<KEY_ID>.p8 at ${ASC_KEY_PATH:-~/.appstoreconnect/private_keys/}")
  fi
  if [ "${#missing[@]}" -gt 0 ]; then
    echo "Error: missing App Store Connect API credentials: ${missing[*]}" >&2
    echo "Save them in ${ASC_CONFIG_FILE} (chmod 600), e.g.:" >&2
    echo "  APPLE_TEAM_ID=\"<YOUR_APPLE_TEAM_ID>\"" >&2
    echo "  ASC_KEY_ID=\"<YOUR_ASC_KEY_ID>\"" >&2
    echo "  ASC_ISSUER_ID=\"<your-issuer-uuid>\"" >&2
    exit 1
  fi
}

upload_ipa_via_altool() {
  local ipa="$1"
  require_asc_credentials
  [ -f "${ipa}" ] || { echo "Error: IPA not found at '${ipa}'" >&2; exit 1; }
  echo "==> Uploading $(basename "${ipa}") to App Store Connect / TestFlight via altool..."
  # altool searches ~/.appstoreconnect/private_keys/AuthKey_<KEY_ID>.p8 automatically.
  xcrun altool --upload-app \
    -f "${ipa}" \
    -t ios \
    --apiKey "${ASC_KEY_ID}" \
    --apiIssuer "${ASC_ISSUER_ID}"
  echo "==> [OK] Upload succeeded! Apple TestFlight will finish processing in ~5-10 min."
  notify_mac "Skein TestFlight" "Upload succeeded: $(basename "${ipa}")"
}

if [ -n "${UPLOAD_ONLY_IPA}" ]; then
  upload_ipa_via_altool "${UPLOAD_ONLY_IPA}"
  exit 0
fi

cd "${REPO_ROOT}"
if [ "${PULL_FIRST}" -eq 1 ]; then
  echo "==> Pulling latest branch changes (--ff-only)..."
  git pull --ff-only
fi

mkdir -p "${CACHE_DIR}" "${DIST_DIR}" "${BUILD_TMP}"

MARKETING_VERSION="$(python3 -c '
import re
text = open("apps/mobile/iosApp/project.yml", encoding="utf-8").read()
m = re.search(r"^\s*MARKETING_VERSION:\s*\"?([0-9A-Za-z._-]+)\"?", text, re.M)
assert m, "MARKETING_VERSION not found in apps/mobile/iosApp/project.yml"
print(m.group(1))
')"

if [ -z "${BUILD_NUMBER}" ]; then
  BUILD_NUMBER="$(date -u +%Y%m%d%H%M%S)"
fi

echo "==> Skein iOS TestFlight local pipeline: v${MARKETING_VERSION} (build ${BUILD_NUMBER})"

# 1. Verify AppIcon is strict opaque 1024x1024 RGB
ICON_PATH="${IOS_APP_DIR}/SkeinApp/Assets.xcassets/AppIcon.appiconset/AppIcon.png"
if [ ! -f "${ICON_PATH}" ]; then
  echo "Error: missing AppIcon at ${ICON_PATH}" >&2
  exit 1
fi
ICON_W="$(sips -g pixelWidth "${ICON_PATH}" | awk '/pixelWidth/{print $2}')"
ICON_H="$(sips -g pixelHeight "${ICON_PATH}" | awk '/pixelHeight/{print $2}')"
ICON_A="$(sips -g hasAlpha "${ICON_PATH}" | awk '/hasAlpha/{print $2}')"
if [ "${ICON_W}" != "1024" ] || [ "${ICON_H}" != "1024" ] || [ "${ICON_A}" != "no" ]; then
  echo "Error: AppIcon must be 1024x1024 with hasAlpha=no (got ${ICON_W}x${ICON_H}, hasAlpha=${ICON_A})" >&2
  exit 1
fi
echo "  [OK] AppIcon verified: 1024x1024 opaque RGB"

# Helper: deterministic content hash across paths (captures committed & uncommitted edits)
compute_tree_hash() {
  python3 - "$@" <<'PY'
import hashlib, os, sys
h = hashlib.sha256()
for raw in sys.argv[1:]:
    if os.path.isfile(raw):
        h.update(raw.encode("utf-8") + b"\0")
        with open(raw, "rb") as f:
            while True:
                chunk = f.read(65536)
                if not chunk:
                    break
                h.update(chunk)
        h.update(b"\n")
    elif os.path.isdir(raw):
        for dirpath, dirnames, filenames in os.walk(raw):
            dirnames[:] = sorted(d for d in dirnames if d not in (".git", "build", ".gradle"))
            for fn in sorted(filenames):
                full = os.path.join(dirpath, fn)
                if os.path.islink(full):
                    continue
                h.update(full.encode("utf-8") + b"\0")
                with open(full, "rb") as f:
                    while True:
                        chunk = f.read(65536)
                        if not chunk:
                            break
                        h.update(chunk)
                h.update(b"\n")
print(h.hexdigest())
PY
}

# 2. Build Go SkeinCore.xcframework (arm64 device only, hash-cached)
GO_XCF="${MOBILE_DIR}/libs/SkeinCore.xcframework"
GO_HASH_FILE="${CACHE_DIR}/skeincore.sha256"
GO_HASH="$(compute_tree_hash go.mod go.sum pkg/mobile pkg/protocol internal/client scripts/build-mobile-sdk.sh)"
PREV_GO_HASH="$(cat "${GO_HASH_FILE}" 2>/dev/null || true)"

if [ "${FORCE_GO}" -eq 0 ] && [ "${GO_HASH}" = "${PREV_GO_HASH}" ] && [ -d "${GO_XCF}/ios-arm64/SkeinCore.framework" ]; then
  echo "==> [SKIP] SkeinCore.xcframework up to date (hash ${GO_HASH:0:12})"
else
  echo "==> Building SkeinCore.xcframework (iOS arm64)..."
  mkdir -p "${MOBILE_DIR}/libs"
  rm -rf "${GO_XCF}"
  gomobile bind -target=ios -iosversion 16.2 -o "${GO_XCF}" ./pkg/mobile
  printf '%s\n' "${GO_HASH}" > "${GO_HASH_FILE}"
  echo "  [OK] Built ${GO_XCF} ($(du -sh "${GO_XCF}" | awk '{print $1}'))"
fi

# 3. Build KMP SkeinShared.xcframework (arm64 device Release only, hash-cached)
KMP_XCF="${MOBILE_DIR}/shared/build/XCFrameworks/release/SkeinShared.xcframework"
KMP_RES="${MOBILE_DIR}/shared/build/XCFrameworks/compose-resources"
KMP_HASH_FILE="${CACHE_DIR}/skeinshared.sha256"
KMP_HASH="$(compute_tree_hash \
  apps/mobile/gradle.properties \
  apps/mobile/settings.gradle.kts \
  apps/mobile/build.gradle.kts \
  apps/mobile/gradle \
  apps/mobile/shared/build.gradle.kts \
  apps/mobile/shared/src \
  design/fonts/ttf)"
PREV_KMP_HASH="$(cat "${KMP_HASH_FILE}" 2>/dev/null || true)"

if [ "${FORCE_KMP}" -eq 0 ] && [ "${KMP_HASH}" = "${PREV_KMP_HASH}" ] && [ -d "${KMP_XCF}/ios-arm64/SkeinShared.framework" ] && [ -d "${KMP_RES}" ]; then
  echo "==> [SKIP] SkeinShared.xcframework up to date (hash ${KMP_HASH:0:12})"
else
  MEM_GB="$(( $(sysctl -n hw.memsize) / 1024 / 1024 / 1024 ))"
  if [ "${MEM_GB}" -ge 12 ]; then
    GRADLE_XMX="7168m"
  else
    GRADLE_XMX="5120m"
  fi
  echo "==> Building SkeinShared.xcframework (iOS arm64 Release, RAM=${MEM_GB}GB, -Xmx${GRADLE_XMX})..."
  (
    cd "${MOBILE_DIR}"
    export GRADLE_OPTS="-Xmx${GRADLE_XMX} -XX:+UseG1GC -Dfile.encoding=UTF-8"
    bash ./gradlew --no-daemon --max-workers=1 \
      -Dorg.gradle.jvmargs="-Xmx${GRADLE_XMX} -XX:+UseG1GC -Dfile.encoding=UTF-8" \
      -Dorg.gradle.caching=true \
      :shared:linkReleaseFrameworkIosArm64 \
      :shared:syncIosComposeResources
  )
  rm -rf "${KMP_XCF}"
  mkdir -p "$(dirname "${KMP_XCF}")"
  xcodebuild -create-xcframework \
    -framework "${MOBILE_DIR}/shared/build/bin/iosArm64/releaseFramework/SkeinShared.framework" \
    -output "${KMP_XCF}"
  printf '%s\n' "${KMP_HASH}" > "${KMP_HASH_FILE}"
  echo "  [OK] Built ${KMP_XCF} ($(du -sh "${KMP_XCF}" | awk '{print $1}'))"
fi

# 4. Generate Xcode project & build unsigned Release .xcarchive
echo "==> Generating Xcode project & archiving Skein v${MARKETING_VERSION} (${BUILD_NUMBER})..."
(
  cd "${IOS_APP_DIR}"
  xcodegen generate
)

ARCHIVE_PATH="${BUILD_TMP}/Skein.xcarchive"
rm -rf "${ARCHIVE_PATH}"
xcodebuild \
  -project "${IOS_APP_DIR}/Skein.xcodeproj" \
  -scheme Skein \
  -configuration Release \
  -destination 'generic/platform=iOS' \
  -derivedDataPath "${BUILD_TMP}/DerivedData" \
  -archivePath "${ARCHIVE_PATH}" \
  CURRENT_PROJECT_VERSION="${BUILD_NUMBER}" \
  CODE_SIGNING_ALLOWED=NO \
  archive | tail -n 20

# 5. Sign locally with Keychain Apple Distribution cert + saved App Store profiles (or fallback to cloud export)
SIGNED_INFO="$(python3 - "${APPLE_TEAM_ID:-}" <<'PY'
import datetime, glob, json, os, plistlib, re, subprocess, sys

wanted_team = sys.argv[1].strip()
prov_dir = os.path.expanduser("~/Library/Developer/Xcode/UserData/Provisioning Profiles")
now = datetime.datetime.now(datetime.timezone.utc).replace(tzinfo=None)

app_prof = None
widget_prof = None
team_id = wanted_team

for p in sorted(glob.glob(os.path.join(prov_dir, "*.mobileprovision"))):
    try:
        raw = subprocess.check_output(["security", "cms", "-D", "-i", p], stderr=subprocess.DEVNULL)
        d = plistlib.loads(raw)
    except Exception:
        continue
    exp = d.get("ExpirationDate")
    if exp is not None and exp <= now:
        continue
    ent = d.get("Entitlements", {})
    if not ent.get("beta-reports-active"):
        continue
    teams = d.get("TeamIdentifier", [])
    if not teams:
        continue
    t = teams[0]
    if wanted_team and t != wanted_team:
        continue
    app_id = ent.get("application-identifier", "")
    uuid = d.get("UUID", "")
    if app_id == f"{t}.io.github.xinghe98.skein":
        app_prof = (p, t, uuid)
        team_id = t
    elif app_id == f"{t}.io.github.xinghe98.skein.live-activity":
        widget_prof = (p, t, uuid)

cert_sha1 = ""
cert_name = ""
if team_id:
    out = subprocess.check_output(["security", "find-identity", "-v", "-p", "codesigning"], text=True)
    for line in out.splitlines():
        m = re.search(r'\)\s+([0-9A-F]{40})\s+"(Apple Distribution: [^"]+\(' + re.escape(team_id) + r'\))"', line)
        if m:
            cert_sha1, cert_name = m.group(1), m.group(2)
            break

print(json.dumps({
    "team_id": team_id,
    "cert_sha1": cert_sha1,
    "cert_name": cert_name,
    "app_profile": app_prof[0] if app_prof else "",
    "app_profile_uuid": app_prof[2] if app_prof else "",
    "widget_profile": widget_prof[0] if widget_prof else "",
    "widget_profile_uuid": widget_prof[2] if widget_prof else "",
}))
PY
)"

TEAM_ID="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["team_id"])' "${SIGNED_INFO}")"
CERT_SHA1="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["cert_sha1"])' "${SIGNED_INFO}")"
CERT_NAME="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["cert_name"])' "${SIGNED_INFO}")"
APP_PROFILE="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["app_profile"])' "${SIGNED_INFO}")"
APP_PROFILE_UUID="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["app_profile_uuid"])' "${SIGNED_INFO}")"
WIDGET_PROFILE="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["widget_profile"])' "${SIGNED_INFO}")"
WIDGET_PROFILE_UUID="$(python3 -c 'import json,sys; print(json.loads(sys.argv[1])["widget_profile_uuid"])' "${SIGNED_INFO}")"

APP_BUNDLE="${ARCHIVE_PATH}/Products/Applications/Skein.app"
WIDGET_BUNDLE="${APP_BUNDLE}/PlugIns/SkeinLiveActivityWidget.appex"
IPA_PATH="${DIST_DIR}/Skein-${MARKETING_VERSION}-${BUILD_NUMBER}-TestFlight.ipa"
LATEST_IPA="${DIST_DIR}/Skein-latest-TestFlight.ipa"

if [ -n "${CERT_SHA1}" ] && [ -n "${APP_PROFILE}" ] && [ -n "${WIDGET_PROFILE}" ]; then
  echo "==> Signing archive locally with ${CERT_NAME}..."
  cp "${WIDGET_PROFILE}" "${WIDGET_BUNDLE}/embedded.mobileprovision"
  cp "${APP_PROFILE}" "${APP_BUNDLE}/embedded.mobileprovision"

  python3 - "${TEAM_ID}" "${CERT_NAME}" "${BUILD_TMP}" "${ARCHIVE_PATH}/Info.plist" <<'PY'
import plistlib, sys, os
team_id, cert_name, tmp_dir, info_path = sys.argv[1:5]

widget_ent = {
    "application-identifier": f"{team_id}.io.github.xinghe98.skein.live-activity",
    "beta-reports-active": True,
    "com.apple.developer.team-identifier": team_id,
    "get-task-allow": False,
}
with open(os.path.join(tmp_dir, "widget.entitlements"), "wb") as f:
    plistlib.dump(widget_ent, f, fmt=plistlib.FMT_XML)

app_ent = {
    "application-identifier": f"{team_id}.io.github.xinghe98.skein",
    "aps-environment": "production",
    "beta-reports-active": True,
    "com.apple.developer.team-identifier": team_id,
    "com.apple.developer.usernotifications.time-sensitive": True,
    "get-task-allow": False,
}
with open(os.path.join(tmp_dir, "app.entitlements"), "wb") as f:
    plistlib.dump(app_ent, f, fmt=plistlib.FMT_XML)

with open(info_path, "rb") as f:
    info = plistlib.load(f)
info["ApplicationProperties"]["Team"] = team_id
info["ApplicationProperties"]["SigningIdentity"] = cert_name
with open(info_path, "wb") as f:
    plistlib.dump(info, f, fmt=plistlib.FMT_XML)
PY

  codesign -f -s "${CERT_SHA1}" \
    --entitlements "${BUILD_TMP}/widget.entitlements" \
    --generate-entitlement-der \
    --strip-disallowed-xattrs \
    "${WIDGET_BUNDLE}"

  codesign -f -s "${CERT_SHA1}" \
    --entitlements "${BUILD_TMP}/app.entitlements" \
    --generate-entitlement-der \
    --strip-disallowed-xattrs \
    "${APP_BUNDLE}"

  codesign --verify --deep --strict "${APP_BUNDLE}"

  STAGE_DIR="${BUILD_TMP}/ipa-stage"
  rm -rf "${STAGE_DIR}" "${IPA_PATH}" "${LATEST_IPA}"
  mkdir -p "${STAGE_DIR}/Payload"
  cp -R "${APP_BUNDLE}" "${STAGE_DIR}/Payload/Skein.app"
  (cd "${STAGE_DIR}" && ditto -ck --sequesterRsrc --keepParent Payload "${IPA_PATH}")
  cp "${IPA_PATH}" "${LATEST_IPA}"
  echo "  [OK] Signed IPA ready: ${IPA_PATH} ($(du -sh "${IPA_PATH}" | awk '{print $1}'))"

  if [ "${BUILD_ONLY}" -eq 1 ]; then
    echo "==> --build-only set; skipping TestFlight upload."
    echo "    Upload later with: scripts/publish-ios-testflight.sh --upload-only '${IPA_PATH}'"
    notify_mac "Skein iOS Build" "Signed IPA ready: v${MARKETING_VERSION} (${BUILD_NUMBER})"
    exit 0
  fi

  if [ "${INTERNAL_ONLY}" -eq 1 ]; then
    require_asc_credentials
    echo "==> Uploading archive as TestFlight Internal Testing Only via xcodebuild -exportArchive..."
    python3 - "${TEAM_ID}" "${BUILD_TMP}/ExportOptions.plist" <<'PY'
import plistlib, sys
team_id, out = sys.argv[1:3]
with open(out, "wb") as f:
    plistlib.dump({
        "destination": "upload",
        "method": "app-store-connect",
        "signingStyle": "automatic",
        "teamID": team_id,
        "stripSwiftSymbols": True,
        "uploadSymbols": True,
        "manageAppVersionAndBuildNumber": False,
        "testFlightInternalTestingOnly": True,
    }, f, fmt=plistlib.FMT_XML)
PY
    xcodebuild -exportArchive \
      -archivePath "${ARCHIVE_PATH}" \
      -exportOptionsPlist "${BUILD_TMP}/ExportOptions.plist" \
      -allowProvisioningUpdates \
      -authenticationKeyPath "${ASC_KEY_PATH}" \
      -authenticationKeyID "${ASC_KEY_ID}" \
      -authenticationKeyIssuerID "${ASC_ISSUER_ID}"
    echo "==> [OK] Internal-only TestFlight upload succeeded! Apple will finish processing in ~5-10 min."
    notify_mac "Skein TestFlight" "Internal-only upload succeeded: v${MARKETING_VERSION} (${BUILD_NUMBER})"
  else
    upload_ipa_via_altool "${IPA_PATH}"
  fi
else
  echo "==> Local Apple Distribution cert/profiles not found; using App Store Connect cloud signing..."
  if [ "${BUILD_ONLY}" -eq 1 ]; then
    echo "Error: --build-only requires local Apple Distribution cert and App Store provisioning profiles." >&2
    exit 1
  fi
  require_asc_credentials
  [ -n "${APPLE_TEAM_ID:-}" ] || { echo "Error: APPLE_TEAM_ID is required for cloud signing." >&2; exit 1; }

  codesign -f -s - --generate-entitlement-der "${WIDGET_BUNDLE}"
  codesign -f -s - --entitlements "${IOS_APP_DIR}/SkeinApp/Skein.entitlements" --generate-entitlement-der "${APP_BUNDLE}"

  python3 - "${APPLE_TEAM_ID}" "${INTERNAL_ONLY}" "${BUILD_TMP}/ExportOptions.plist" <<'PY'
import plistlib, sys
team_id, internal_only, out = sys.argv[1:4]
opts = {
    "destination": "upload",
    "method": "app-store-connect",
    "signingStyle": "automatic",
    "teamID": team_id,
    "stripSwiftSymbols": True,
    "uploadSymbols": True,
    "manageAppVersionAndBuildNumber": False,
}
if internal_only == "1":
    opts["testFlightInternalTestingOnly"] = True
with open(out, "wb") as f:
    plistlib.dump(opts, f, fmt=plistlib.FMT_XML)
PY

  xcodebuild -exportArchive \
    -archivePath "${ARCHIVE_PATH}" \
    -exportOptionsPlist "${BUILD_TMP}/ExportOptions.plist" \
    -allowProvisioningUpdates \
    -authenticationKeyPath "${ASC_KEY_PATH}" \
    -authenticationKeyID "${ASC_KEY_ID}" \
    -authenticationKeyIssuerID "${ASC_ISSUER_ID}"

  echo "==> [OK] Cloud-signed upload succeeded!"
  notify_mac "Skein TestFlight" "Cloud upload succeeded: v${MARKETING_VERSION} (${BUILD_NUMBER})"
fi
