#!/usr/bin/env bash
# Build an AppImage containing the static WIRE binary.
# Environment: VERSION (default 1.5.0), GOARCH (host default), BINARY,
# OUT (default dist), BUILD_DIR, APPIMAGETOOL (path/command; downloaded if
# absent from the official AppImage/appimagetool continuous release).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-1.5.0}"
GOARCH="${GOARCH:-$(go env GOARCH)}"
BINARY="${BINARY:-$ROOT/bin/wire}"
OUT="${OUT:-$ROOT/dist}"
BUILD_DIR="${BUILD_DIR:-$ROOT/build/appimage-${VERSION}-${GOARCH}}"
APPIMAGETOOL="${APPIMAGETOOL:-}"

case "$GOARCH" in
  amd64) APPIMAGE_ARCH=x86_64 ;;
  arm64) APPIMAGE_ARCH=aarch64 ;;
  386)   APPIMAGE_ARCH=i686 ;;
  arm)   APPIMAGE_ARCH=armhf ;;
  *)     APPIMAGE_ARCH="$GOARCH" ;;
esac

if [[ ! -x "$BINARY" ]]; then
  echo "build-appimage: binary not found/executable: $BINARY" >&2
  exit 1
fi

# Resolve appimagetool: explicit path/command, PATH, or download official tool.
TOOL=""
if [[ -n "$APPIMAGETOOL" ]]; then
  if [[ -x "$APPIMAGETOOL" ]]; then
    TOOL="$APPIMAGETOOL"
  elif command -v "$APPIMAGETOOL" >/dev/null 2>&1; then
    TOOL="$(command -v "$APPIMAGETOOL")"
  fi
fi
if [[ -z "$TOOL" ]] && command -v appimagetool >/dev/null 2>&1; then
  TOOL="$(command -v appimagetool)"
fi
if [[ -z "$TOOL" ]]; then
  TOOL_DIR="$ROOT/build/tools"
  TOOL="$TOOL_DIR/appimagetool-${APPIMAGE_ARCH}.AppImage"
  if [[ ! -x "$TOOL" ]]; then
    mkdir -p "$TOOL_DIR"
    URL="https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-${APPIMAGE_ARCH}.AppImage"
    echo "downloading appimagetool ($APPIMAGE_ARCH) from $URL" >&2
    if command -v curl >/dev/null 2>&1; then
      curl -fsSL --retry 3 -o "$TOOL" "$URL"
    elif command -v wget >/dev/null 2>&1; then
      wget -qO "$TOOL" "$URL"
    else
      echo "build-appimage: curl or wget is required to download appimagetool" >&2
      exit 1
    fi
    chmod +x "$TOOL"
  fi
fi

APPDIR="$BUILD_DIR/WIRE.AppDir"
rm -rf "$BUILD_DIR"
mkdir -p "$APPDIR/usr/bin" "$APPDIR/usr/share/applications" \
  "$APPDIR/usr/share/icons/hicolor/256x256/apps" "$APPDIR/usr/share/icons/hicolor/scalable/apps" \
  "$APPDIR/usr/share/doc/wire" "$APPDIR/usr/share/man/man1" "$OUT"
install -m 0755 "$BINARY" "$APPDIR/usr/bin/wire"
install -m 0644 "$ROOT/packaging/linux/wire.desktop" "$APPDIR/wire.desktop"
install -m 0644 "$ROOT/packaging/linux/wire.desktop" "$APPDIR/usr/share/applications/wire.desktop"
install -m 0644 "$ROOT/packaging/icons/wire.png" "$APPDIR/wire.png"
install -m 0644 "$ROOT/packaging/icons/wire.png" "$APPDIR/.DirIcon"
install -m 0644 "$ROOT/packaging/icons/wire.png" "$APPDIR/usr/share/icons/hicolor/256x256/apps/wire.png"
install -m 0644 "$ROOT/packaging/icons/wire.svg" "$APPDIR/usr/share/icons/hicolor/scalable/apps/wire.svg"
install -m 0644 "$ROOT/README.md" "$APPDIR/usr/share/doc/wire/README.md"
install -m 0644 "$ROOT/internal/gui/assets/fonts/DEJAVU-LICENSE.txt" "$APPDIR/usr/share/doc/wire/DEJAVU-LICENSE.txt"
gzip -9nc "$ROOT/packaging/man/wire.1" > "$APPDIR/usr/share/man/man1/wire.1.gz"
chmod 0644 "$APPDIR/usr/share/man/man1/wire.1.gz"
cat > "$APPDIR/AppRun" <<'APPRUN'
#!/bin/sh
HERE="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
exec "$HERE/usr/bin/wire" "$@"
APPRUN
chmod 0755 "$APPDIR/AppRun"

OUTFILE="$OUT/wire-${VERSION}-${APPIMAGE_ARCH}.AppImage"
RUN=("$TOOL")
case "$TOOL" in
  *.AppImage)
    if [[ ! -x "$TOOL" || "$TOOL" == *.AppImage ]]; then
      RUN=("$TOOL" --appimage-extract-and-run)
    fi
    ;;
esac
# Suppress appstream validation noise; AppRun/desktop/icon are installed above.
if ARCH="$APPIMAGE_ARCH" APPIMAGE_EXTRACT_AND_RUN=1 "${RUN[@]}" --no-appstream "$APPDIR" "$OUTFILE" >/dev/null 2>&1; then
  :
else
  # Older appimagetool builds may not accept --no-appstream.
  ARCH="$APPIMAGE_ARCH" APPIMAGE_EXTRACT_AND_RUN=1 "${RUN[@]}" "$APPDIR" "$OUTFILE" >/dev/null
fi
chmod +x "$OUTFILE"
echo "built $OUTFILE"
