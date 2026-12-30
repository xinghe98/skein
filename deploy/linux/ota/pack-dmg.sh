#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -lt 2 ]; then
  echo "Usage: pack-dmg.sh <app-tar-gz> <out-dmg> [volume-name] [app-name]" >&2
  exit 2
fi

APP_TAR="$1"
OUT_DMG="$2"
VOL_NAME="${3:-Skein}"
APP_NAME="${4:-skein.app}"

if [ ! -f "$APP_TAR" ]; then
  echo "Error: input archive '$APP_TAR' not found" >&2
  exit 1
fi

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

STAGE_DIR="$WORK_DIR/stage"
mkdir -p "$STAGE_DIR"
tar -xzf "$APP_TAR" -C "$STAGE_DIR"

if [ ! -d "$STAGE_DIR/$APP_NAME" ]; then
  FOUND_APP="$(find "$STAGE_DIR" -maxdepth 2 -type d -name '*.app' | head -n 1 || true)"
  if [ -z "$FOUND_APP" ]; then
    echo "Error: no .app bundle found inside '$APP_TAR'" >&2
    exit 1
  fi
  APP_NAME="$(basename "$FOUND_APP")"
  if [ "$(dirname "$FOUND_APP")" != "$STAGE_DIR" ]; then
    mv "$FOUND_APP" "$STAGE_DIR/$APP_NAME"
  fi
fi

# Normalize POSIX permissions so macOS executables & dylibs are always 0755 inside HFS+
find "$STAGE_DIR/$APP_NAME" -type d -exec chmod 755 {} +
find "$STAGE_DIR/$APP_NAME" -type f -exec chmod 644 {} +
if [ -d "$STAGE_DIR/$APP_NAME/Contents/MacOS" ]; then
  find "$STAGE_DIR/$APP_NAME/Contents/MacOS" -type f -exec chmod 755 {} +
fi
if [ -f "$STAGE_DIR/$APP_NAME/Contents/Resources/skeind" ]; then
  chmod 755 "$STAGE_DIR/$APP_NAME/Contents/Resources/skeind"
fi
if [ -d "$STAGE_DIR/$APP_NAME/Contents/Resources" ]; then
  find "$STAGE_DIR/$APP_NAME/Contents/Resources" -type f -name '*.dylib' -exec chmod 755 {} +
fi

# Add standard macOS drag-and-drop symlink: Applications -> /Applications
ln -s /Applications "$STAGE_DIR/Applications"

# Build an HFS+ disk image with Apple Partition Map (APM) + Rock Ridge via xorriso.
# Use -R (NOT -r) so owner-writable 0755/0644 permissions normalized above are
# preserved when users drag skein.app into /Applications (allowing in-place self-updates).
RAW_ISO="$WORK_DIR/uncompressed.iso"
xorriso -as mkisofs \
  -quiet \
  -V "$VOL_NAME" \
  -hfsplus \
  -apm-block-size 2048 \
  -R \
  -D \
  -no-pad \
  -o "$RAW_ISO" \
  "$STAGE_DIR"

OUT_DIR="$(dirname "$OUT_DMG")"
mkdir -p "$OUT_DIR"
TMP_DMG="${OUT_DMG}.tmp"
rm -f "$TMP_DMG"

# Compress into standard Apple UDIF UDZO compressed .dmg
dmg "$RAW_ISO" "$TMP_DMG" >/dev/null
chmod 644 "$TMP_DMG"
mv -f "$TMP_DMG" "$OUT_DMG"

echo "OK: $OUT_DMG ($(stat -c%s "$OUT_DMG") bytes)"
