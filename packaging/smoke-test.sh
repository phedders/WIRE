#!/usr/bin/env bash
# Smoke-test built WIRE release artifacts.
#
# Usage: packaging/smoke-test.sh [DIST_DIR] [VERSION] [GOARCH]
#
# Verifies the static binary, .deb, .rpm, AppImage and checksums.txt in
# DIST_DIR. On CI runners (root or passwordless sudo) the .deb and .rpm are
# actually installed, exercised and uninstalled. Without those privileges the
# package payloads are extracted and tested from a temporary directory, so the
# script also works for local builds.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST="${1:-$ROOT/dist}"
VERSION="${2:-1.8.0}"
GOARCH="${3:-$(go env GOARCH)}"
# Resolve DIST to an absolute path: package extraction tests run in subshells
# with a temporary working directory.
[[ -d "$DIST" ]] || { echo "smoke-test: FAIL: artifact directory not found: $DIST" >&2; exit 1; }
DIST="$(cd "$DIST" && pwd)"

case "$GOARCH" in
  amd64)
    DEB_ARCH=amd64
    RPM_ARCH=x86_64
    APPIMAGE_ARCH=x86_64
    ;;
  arm64)
    DEB_ARCH=arm64
    RPM_ARCH=aarch64
    APPIMAGE_ARCH=aarch64
    ;;
  386)
    DEB_ARCH=i386
    RPM_ARCH=i686
    APPIMAGE_ARCH=i686
    ;;
  arm)
    DEB_ARCH=armhf
    RPM_ARCH=armv7hl
    APPIMAGE_ARCH=armhf
    ;;
  *)
    DEB_ARCH="$GOARCH"
    RPM_ARCH="$GOARCH"
    APPIMAGE_ARCH="$GOARCH"
    ;;
esac

META_VERSION="${VERSION//-/\~}"
BINARY="$DIST/wire-linux-$GOARCH"
DEB="$DIST/wire_${META_VERSION}_${DEB_ARCH}.deb"
RPM="$DIST/wire-${META_VERSION}-1.${RPM_ARCH}.rpm"
APPIMAGE="$DIST/wire-${VERSION}-${APPIMAGE_ARCH}.AppImage"
CHECKSUMS="$DIST/checksums.txt"

fail() {
  echo "smoke-test: FAIL: $*" >&2
  exit 1
}

pass() {
  echo "smoke-test: ok: $*"
}

need_file() {
  [[ -f "$1" ]] || fail "missing $2: $1"
}

for f in "$BINARY" "$DEB" "$RPM" "$APPIMAGE" "$CHECKSUMS"; do
  need_file "$f" "artifact"
done

# ---- Privilege handling for real package installs ---------------------------
SUDO=()
CAN_INSTALL=false
if [[ ${EUID} -eq 0 ]]; then
  CAN_INSTALL=true
elif command -v sudo >/dev/null 2>&1 && sudo -n true 2>/dev/null; then
  SUDO=(sudo)
  CAN_INSTALL=true
fi

TMP="$(mktemp -d "${TMPDIR:-/tmp}/wire-smoke.XXXXXX")"
INSTALLED_DEB=false
INSTALLED_RPM=false
cleanup() {
  set +e
  if [[ "$INSTALLED_RPM" == true ]]; then
    "${SUDO[@]}" rpm -e wire >/dev/null 2>&1 || true
  fi
  if [[ "$INSTALLED_DEB" == true ]]; then
    "${SUDO[@]}" dpkg -r wire >/dev/null 2>&1 || true
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

check_version_output() {
  local got="$1" label="$2"
  [[ "$got" == "wire $VERSION (format 1)" ]] || \
    fail "$label reported '$got', expected 'wire $VERSION (format 1)'"
  pass "$label version $VERSION"
}

check_common_files() {
  local base="$1" label="$2"
  [[ -x "$base/usr/bin/wire" ]] || fail "$label: missing executable usr/bin/wire"
  [[ -f "$base/usr/share/applications/wire.desktop" ]] || fail "$label: missing desktop file"
  [[ -f "$base/usr/share/icons/hicolor/256x256/apps/wire.png" ]] || fail "$label: missing 256px icon"
  [[ -f "$base/usr/share/doc/wire/README.md" ]] || fail "$label: missing README.md"
  [[ -f "$base/usr/share/doc/wire/DEJAVU-LICENSE.txt" ]] || fail "$label: missing DEJAVU-LICENSE.txt"
  [[ -f "$base/usr/share/man/man1/wire.1.gz" ]] || fail "$label: missing man page usr/share/man/man1/wire.1.gz"
  if command -v gzip >/dev/null 2>&1; then
    gzip -t "$base/usr/share/man/man1/wire.1.gz" || fail "$label: man page is not valid gzip"
    gzip -dc "$base/usr/share/man/man1/wire.1.gz" | grep -q '^\.TH WIRE 1' || fail "$label: man page has unexpected content"
  fi
  if command -v desktop-file-validate >/dev/null 2>&1; then
    desktop-file-validate "$base/usr/share/applications/wire.desktop" || \
      fail "$label: desktop file validation failed"
  fi
  pass "$label man page"
}

check_report() {
  local out="$1" label="$2"
  [[ -s "$out" ]] || fail "$label: functional report output is empty"
  grep -q "WIRE $VERSION" "$out" || fail "$label: report does not mention version $VERSION"
  pass "$label functional report"
}

# ---- Checksums ---------------------------------------------------------------
(cd "$DIST" && sha256sum -c checksums.txt >/dev/null) || fail "checksums.txt verification failed"
pass "checksums.txt"

# ---- Static binary -----------------------------------------------------------
[[ -x "$BINARY" ]] || chmod +x "$BINARY" 2>/dev/null || true
check_version_output "$("$BINARY" version)" "static binary ($GOARCH)"
"$BINARY" --no-commands --format mermaid --output "$TMP/static.mmd"
check_report "$TMP/static.mmd" "static binary"

# ---- Debian package ----------------------------------------------------------
if [[ "$CAN_INSTALL" == true ]] && command -v dpkg >/dev/null 2>&1; then
  "${SUDO[@]}" dpkg -i "$DEB" >/dev/null
  INSTALLED_DEB=true
  check_common_files "" "deb"
  [[ -f /usr/share/doc/wire/copyright ]] || fail "deb: missing copyright file"
  check_version_output "$(/usr/bin/wire version)" "deb (installed)"
  /usr/bin/wire --no-commands --format mermaid --output "$TMP/deb.mmd"
  check_report "$TMP/deb.mmd" "deb (installed)"
  "${SUDO[@]}" dpkg -r wire >/dev/null
  INSTALLED_DEB=false
else
  command -v dpkg-deb >/dev/null 2>&1 || fail "dpkg-deb is required to inspect the .deb"
  mkdir -p "$TMP/deb"
  dpkg-deb -x "$DEB" "$TMP/deb"
  check_common_files "$TMP/deb" "deb (extracted)"
  [[ -f "$TMP/deb/usr/share/doc/wire/copyright" ]] || fail "deb: missing copyright file"
  check_version_output "$("$TMP/deb/usr/bin/wire" version)" "deb (extracted)"
  "$TMP/deb/usr/bin/wire" --no-commands --format mermaid --output "$TMP/deb.mmd"
  check_report "$TMP/deb.mmd" "deb (extracted)"
  echo "smoke-test: note: no root/sudo; tested extracted .deb payload instead of installing"
fi
pass "Debian package"

# ---- RPM package -------------------------------------------------------------
if [[ "$CAN_INSTALL" == true ]] && command -v rpm >/dev/null 2>&1; then
  # Ensure the RPM database exists on Debian/Ubuntu runners.
  "${SUDO[@]}" rpm --initdb >/dev/null 2>&1 || true
  "${SUDO[@]}" rpm -i --nodeps "$RPM" >/dev/null
  INSTALLED_RPM=true
  check_common_files "" "rpm"
  check_version_output "$(/usr/bin/wire version)" "rpm (installed)"
  /usr/bin/wire --no-commands --format mermaid --output "$TMP/rpm.mmd"
  check_report "$TMP/rpm.mmd" "rpm (installed)"
  "${SUDO[@]}" rpm -e wire >/dev/null
  INSTALLED_RPM=false
else
  command -v rpm2cpio >/dev/null 2>&1 || fail "rpm2cpio is required to inspect the .rpm"
  command -v cpio >/dev/null 2>&1 || fail "cpio is required to inspect the .rpm"
  mkdir -p "$TMP/rpm"
  (cd "$TMP/rpm" && rpm2cpio "$RPM" | cpio -idmu --quiet)
  check_common_files "$TMP/rpm" "rpm (extracted)"
  check_version_output "$("$TMP/rpm/usr/bin/wire" version)" "rpm (extracted)"
  "$TMP/rpm/usr/bin/wire" --no-commands --format mermaid --output "$TMP/rpm.mmd"
  check_report "$TMP/rpm.mmd" "rpm (extracted)"
  echo "smoke-test: note: no root/sudo; tested extracted .rpm payload instead of installing"
fi
pass "RPM package"

# ---- AppImage ----------------------------------------------------------------
[[ -x "$APPIMAGE" ]] || chmod +x "$APPIMAGE" 2>/dev/null || true
check_version_output "$("$APPIMAGE" --appimage-extract-and-run version)" "AppImage"
"$APPIMAGE" --appimage-extract-and-run --no-commands --format mermaid --output "$TMP/appimage.mmd"
check_report "$TMP/appimage.mmd" "AppImage"
mkdir -p "$TMP/appimg"
(cd "$TMP/appimg" && "$APPIMAGE" --appimage-extract >/dev/null)
APPROOT="$TMP/appimg/squashfs-root"
[[ -x "$APPROOT/usr/bin/wire" ]] || fail "AppImage: missing usr/bin/wire"
[[ -f "$APPROOT/wire.desktop" ]] || fail "AppImage: missing top-level wire.desktop"
[[ -f "$APPROOT/wire.png" ]] || fail "AppImage: missing top-level wire.png"
[[ -f "$APPROOT/usr/share/doc/wire/README.md" ]] || fail "AppImage: missing README.md"
[[ -f "$APPROOT/usr/share/doc/wire/DEJAVU-LICENSE.txt" ]] || fail "AppImage: missing DEJAVU-LICENSE.txt"
[[ -f "$APPROOT/usr/share/man/man1/wire.1.gz" ]] || fail "AppImage: missing usr/share/man/man1/wire.1.gz"
if command -v gzip >/dev/null 2>&1; then
  gzip -t "$APPROOT/usr/share/man/man1/wire.1.gz" || fail "AppImage: man page is not valid gzip"
fi
pass "AppImage"

echo "smoke-test: all checks passed for $VERSION ($GOARCH)"
