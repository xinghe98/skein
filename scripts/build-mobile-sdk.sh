#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

TARGET="all"
ANDROID_API="26"
OUT_AAR="${REPO_ROOT}/apps/mobile/libs/skein-mobile.aar"
OUT_XCFRAMEWORK="${REPO_ROOT}/apps/mobile/libs/SkeinCore.xcframework"

usage() {
  cat <<'EOF'
Usage: build-mobile-sdk.sh [options]

Options:
  --target android|ios|all       Target mobile SDKs to build (default: all)
  --android-api <level>          Android API level for gomobile bind (default: 26)
  --out-aar <path>               Output path for Android AAR
                                 (default: apps/mobile/libs/skein-mobile.aar)
  --out-xcframework <path>       Output path for iOS XCFramework
                                 (default: apps/mobile/libs/SkeinCore.xcframework)
  -h, --help                     Show this help message
EOF
}

abs_path() {
  case "$1" in
    /*) printf '%s\n' "$1" ;;
    [A-Za-z]:/*|[A-Za-z]:\\*) printf '%s\n' "$1" ;;
    *) printf '%s/%s\n' "$(pwd)" "$1" ;;
  esac
}

while [ $# -gt 0 ]; do
  case "$1" in
    --target)
      [ $# -ge 2 ] || { echo "Error: --target requires a value (android|ios|all)" >&2; exit 2; }
      TARGET="$2"
      shift 2
      ;;
    --target=*)
      TARGET="${1#*=}"
      shift
      ;;
    --android-api)
      [ $# -ge 2 ] || { echo "Error: --android-api requires a numeric API level" >&2; exit 2; }
      ANDROID_API="$2"
      shift 2
      ;;
    --android-api=*)
      ANDROID_API="${1#*=}"
      shift
      ;;
    --out-aar)
      [ $# -ge 2 ] || { echo "Error: --out-aar requires a path" >&2; exit 2; }
      OUT_AAR="$(abs_path "$2")"
      shift 2
      ;;
    --out-aar=*)
      OUT_AAR="$(abs_path "${1#*=}")"
      shift
      ;;
    --out-xcframework)
      [ $# -ge 2 ] || { echo "Error: --out-xcframework requires a path" >&2; exit 2; }
      OUT_XCFRAMEWORK="$(abs_path "$2")"
      shift 2
      ;;
    --out-xcframework=*)
      OUT_XCFRAMEWORK="$(abs_path "${1#*=}")"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "Error: unknown argument: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

case "${TARGET}" in
  android|ios|all) ;;
  *)
    echo "Error: invalid --target '${TARGET}' (expected android, ios, or all)" >&2
    exit 2
    ;;
esac

case "${ANDROID_API}" in
  ''|*[!0-9]*)
    echo "Error: invalid --android-api '${ANDROID_API}' (must be a positive integer)" >&2
    exit 2
    ;;
esac
if [ "${ANDROID_API}" -le 0 ]; then
  echo "Error: invalid --android-api '${ANDROID_API}' (must be > 0)" >&2
  exit 2
fi

if [ "${TARGET}" = "ios" ] && [ "$(uname -s)" != "Darwin" ]; then
  cat >&2 <<EOF
Error: iOS XCFramework build requires macOS (Darwin) with Xcode installed (current OS: $(uname -s)).
EOF
  exit 1
fi

export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"
# gomobile bind invokes native C/Clang toolchains for JNI/ObjC bridges; avoid inheriting CGO_ENABLED=0.
unset CGO_ENABLED

if ! command -v go >/dev/null 2>&1; then
  cat >&2 <<'EOF'
Error: 'go' was not found in PATH.
Install Go 1.24+ from https://go.dev/dl/ and ensure 'go' is on PATH.
EOF
  exit 1
fi

normalize_dir() {
  d="$1"
  if command -v cygpath >/dev/null 2>&1; then
    case "$(uname -s)" in
      MINGW*|MSYS*|CYGWIN*) d="$(cygpath -u "$d")" ;;
    esac
  fi
  printf '%s\n' "$d"
}

resolve_go_tool() {
  tool="$1"
  if command -v "${tool}" >/dev/null 2>&1; then
    command -v "${tool}"
    return 0
  fi

  gobin="$(go env GOBIN 2>/dev/null || true)"
  if [ -n "${gobin}" ]; then
    dir="$(normalize_dir "${gobin}")"
    for cand in "${dir}/${tool}" "${dir}/${tool}.exe"; do
      if [ -f "${cand}" ]; then
        printf '%s\n' "${cand}"
        return 0
      fi
    done
  fi

  gopath_raw="$(go env GOPATH 2>/dev/null || true)"
  if [ -n "${gopath_raw}" ]; then
    old_ifs="${IFS}"
    case "$(uname -s)" in
      MINGW*|MSYS*|CYGWIN*) IFS=';' ;;
      *) IFS=':' ;;
    esac
    for entry in ${gopath_raw}; do
      [ -n "${entry}" ] || continue
      dir="$(normalize_dir "${entry}")/bin"
      for cand in "${dir}/${tool}" "${dir}/${tool}.exe"; do
        if [ -f "${cand}" ]; then
          IFS="${old_ifs}"
          printf '%s\n' "${cand}"
          return 0
        fi
      done
    done
    IFS="${old_ifs}"
  fi

  return 1
}

GOMOBILE_BIN="$(resolve_go_tool gomobile || true)"
if [ -z "${GOMOBILE_BIN}" ]; then
  cat >&2 <<'EOF'
Error: 'gomobile' (golang.org/x/mobile/cmd/gomobile) was not found in PATH or GOPATH/bin.
Install and initialize gomobile with:
  go install golang.org/x/mobile/cmd/gomobile@latest
  go install golang.org/x/mobile/cmd/gobind@latest
  gomobile init
Then add "$(go env GOPATH)/bin" to your PATH.
EOF
  exit 1
fi

GOMOBILE_DIR="$(dirname "${GOMOBILE_BIN}")"
case ":${PATH}:" in
  *":${GOMOBILE_DIR}:"*) ;;
  *) export PATH="${GOMOBILE_DIR}:${PATH}" ;;
esac

GOBIND_BIN="$(resolve_go_tool gobind || true)"
if [ -z "${GOBIND_BIN}" ]; then
  cat >&2 <<'EOF'
Error: 'gobind' (golang.org/x/mobile/cmd/gobind) was not found in PATH or GOPATH/bin.
Install it with:
  go install golang.org/x/mobile/cmd/gobind@latest
  gomobile init
EOF
  exit 1
fi

check_android_env() {
  if [ -z "${ANDROID_HOME:-}" ] && [ -n "${ANDROID_SDK_ROOT:-}" ]; then
    export ANDROID_HOME="${ANDROID_SDK_ROOT}"
  fi
  if [ -z "${ANDROID_HOME:-}" ] || [ ! -d "${ANDROID_HOME}" ]; then
    cat >&2 <<EOF
Error: ANDROID_HOME is not set or does not exist (current: '${ANDROID_HOME:-}').
Export ANDROID_HOME to your Android SDK directory, for example:
  export ANDROID_HOME="\$HOME/Library/Android/sdk"   # macOS
  export ANDROID_HOME="\$HOME/Android/Sdk"           # Linux
Ensure Android SDK Platform ${ANDROID_API} and Android NDK are installed.
EOF
    exit 1
  fi

  ndk_found=0
  if [ -n "${ANDROID_NDK_HOME:-}" ] && [ -d "${ANDROID_NDK_HOME}" ]; then
    ndk_found=1
  elif [ -d "${ANDROID_HOME}/ndk" ]; then
    for d in "${ANDROID_HOME}/ndk"/*; do
      if [ -d "${d}" ]; then
        ndk_found=1
        break
      fi
    done
  fi
  if [ "${ndk_found}" -eq 0 ] && [ -d "${ANDROID_HOME}/ndk-bundle" ]; then
    ndk_found=1
  fi

  if [ "${ndk_found}" -eq 0 ]; then
    cat >&2 <<EOF
Error: Android NDK was not found under '${ANDROID_HOME}/ndk/*' or '${ANDROID_HOME}/ndk-bundle', and ANDROID_NDK_HOME is unset.
Install Android NDK (Side by side) via Android Studio SDK Manager or:
  sdkmanager "ndk;26.3.11579264" "platforms;android-${ANDROID_API}"
Or export ANDROID_NDK_HOME to an installed NDK directory.
EOF
    exit 1
  fi
}

build_android() {
  check_android_env
  mkdir -p "$(dirname "${OUT_AAR}")"
  echo "==> Building Android AAR (${OUT_AAR}, API ${ANDROID_API})..."
  "${GOMOBILE_BIN}" bind -target=android -androidapi "${ANDROID_API}" -javapkg=io.github.xinghe98.skein.core -o "${OUT_AAR}" ./pkg/mobile
  echo "  [OK] ${OUT_AAR}"
}

build_ios() {
  host_os="$(uname -s)"
  if [ "${host_os}" != "Darwin" ]; then
    if [ "${TARGET}" = "ios" ]; then
      cat >&2 <<EOF
Error: iOS XCFramework build requires macOS (Darwin) with Xcode installed (current OS: ${host_os}).
EOF
      exit 1
    fi
    echo "==> [SKIP] iOS XCFramework build requires macOS (Darwin); skipping on ${host_os}."
    return 0
  fi

  if ! command -v xcrun >/dev/null 2>&1 ||
     ! xcrun --sdk iphoneos --show-sdk-path >/dev/null 2>&1 ||
     ! xcrun --sdk iphonesimulator --show-sdk-path >/dev/null 2>&1; then
    cat >&2 <<'EOF'
Error: Xcode iOS / iOS Simulator SDKs were not found via 'xcrun'.
Install Xcode from the App Store and run:
  sudo xcode-select -s /Applications/Xcode.app/Contents/Developer
  xcodebuild -runFirstLaunch
EOF
    exit 1
  fi

  mkdir -p "$(dirname "${OUT_XCFRAMEWORK}")"
  echo "==> Building iOS + Simulator XCFramework (${OUT_XCFRAMEWORK}, iOS 16.2+)..."
  "${GOMOBILE_BIN}" bind -target=ios,iossimulator -iosversion 16.2 -o "${OUT_XCFRAMEWORK}" ./pkg/mobile
  echo "  [OK] ${OUT_XCFRAMEWORK}"
}

cd "${REPO_ROOT}"

case "${TARGET}" in
  android)
    build_android
    ;;
  ios)
    build_ios
    ;;
  all)
    build_android
    build_ios
    ;;
esac
