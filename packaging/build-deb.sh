#!/usr/bin/env bash
# Build a Debian .deb package containing the static WIRE binary.
# Environment: VERSION (default 1.9.0), GOARCH (host default), BINARY
# (default bin/wire), OUT (default dist), BUILD_DIR (default build/...).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-1.9.0}"
GOARCH="${GOARCH:-$(go env GOARCH)}"
BINARY="${BINARY:-$ROOT/bin/wire}"
OUT="${OUT:-$ROOT/dist}"
BUILD_DIR="${BUILD_DIR:-$ROOT/build/deb-${VERSION}-${GOARCH}}"

case "$GOARCH" in
  amd64) DEB_ARCH=amd64 ;;
  arm64) DEB_ARCH=arm64 ;;
  386)   DEB_ARCH=i386 ;;
  arm)   DEB_ARCH=armhf ;;
  *)     DEB_ARCH="$GOARCH" ;;
esac
# Debian upstream versions use '~' for pre-release separators, not '-'.
META_VERSION="${VERSION//-/\~}"
STAGE="$BUILD_DIR/root"

if [[ ! -x "$BINARY" ]]; then
  echo "build-deb: binary not found/executable: $BINARY" >&2
  exit 1
fi
if ! command -v dpkg-deb >/dev/null 2>&1; then
  echo "build-deb: dpkg-deb is required (install dpkg)" >&2
  exit 1
fi

rm -rf "$BUILD_DIR"
mkdir -p "$STAGE/DEBIAN" "$STAGE/usr/bin" "$STAGE/usr/share/applications" \
  "$STAGE/usr/share/icons/hicolor/256x256/apps" "$STAGE/usr/share/doc/wire" \
  "$STAGE/usr/share/man/man1" "$OUT"

install -m 0755 "$BINARY" "$STAGE/usr/bin/wire"
install -m 0644 "$ROOT/packaging/linux/wire.desktop" "$STAGE/usr/share/applications/wire.desktop"
install -m 0644 "$ROOT/packaging/icons/wire.png" "$STAGE/usr/share/icons/hicolor/256x256/apps/wire.png"
install -m 0644 "$ROOT/README.md" "$STAGE/usr/share/doc/wire/README.md"
install -m 0644 "$ROOT/packaging/linux/copyright" "$STAGE/usr/share/doc/wire/copyright"
install -m 0644 "$ROOT/internal/gui/assets/fonts/DEJAVU-LICENSE.txt" "$STAGE/usr/share/doc/wire/DEJAVU-LICENSE.txt"
gzip -9nc "$ROOT/packaging/man/wire.1" > "$STAGE/usr/share/man/man1/wire.1.gz"
chmod 0644 "$STAGE/usr/share/man/man1/wire.1.gz"

INSTALLED_SIZE="$(du -sk "$STAGE/usr" | cut -f1)"
cat > "$STAGE/DEBIAN/control" <<CONTROL
Package: wire
Version: ${META_VERSION}
Section: utils
Priority: optional
Architecture: ${DEB_ARCH}
Installed-Size: ${INSTALLED_SIZE}
Maintainer: WIRE contributors <phedders@users.noreply.github.com>
Homepage: https://github.com/phedders/WIRE
Description: Whole-system Inventory & Relationship Explorer
 WIRE builds one directed flow map of a running Linux system: hardware bus
 topology, driver modules, storage stacks, filesystems and mounts, network
 interfaces and routes, TTYs, audio routing, systemd units and naming aliases.
 It includes a CLI report, Bubble Tea TUI and a native Wayland/X11 desktop GUI.
 The binary is statically linked and has no runtime library dependencies.
CONTROL
# Post-install cache refresh is best-effort and must never fail installation.
cat > "$STAGE/DEBIAN/postinst" <<'POSTINST'
#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q -f -t /usr/share/icons/hicolor || true
fi
exit 0
POSTINST
chmod 0755 "$STAGE/DEBIAN/postinst"

DEB_FILE="$OUT/wire_${META_VERSION}_${DEB_ARCH}.deb"
dpkg-deb --root-owner-group --build "$STAGE" "$DEB_FILE" >/dev/null
echo "built $DEB_FILE"
