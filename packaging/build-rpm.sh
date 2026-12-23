#!/usr/bin/env bash
# Build an RPM package containing the static WIRE binary.
# Environment: VERSION (default 1.2.0), GOARCH (host default), BINARY,
# OUT (default dist), BUILD_DIR, RPM_RELEASE (default 1).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-1.2.0}"
GOARCH="${GOARCH:-$(go env GOARCH)}"
BINARY="${BINARY:-$ROOT/bin/wire}"
OUT="${OUT:-$ROOT/dist}"
RPM_RELEASE="${RPM_RELEASE:-1}"
BUILD_DIR="${BUILD_DIR:-$ROOT/build/rpm-${VERSION}-${GOARCH}}"

case "$GOARCH" in
  amd64) RPM_ARCH=x86_64 ;;
  arm64) RPM_ARCH=aarch64 ;;
  386)   RPM_ARCH=i686 ;;
  arm)   RPM_ARCH=armv7hl ;;
  *)     RPM_ARCH="$GOARCH" ;;
esac
# RPM Version may contain letters/digits/._+~ but not '-'.
RPM_VERSION="${VERSION//-/\~}"
TOP="$BUILD_DIR/rpmbuild"

if [[ ! -x "$BINARY" ]]; then
  echo "build-rpm: binary not found/executable: $BINARY" >&2
  exit 1
fi
if ! command -v rpmbuild >/dev/null 2>&1; then
  echo "build-rpm: rpmbuild is required (install rpm)" >&2
  exit 1
fi

rm -rf "$BUILD_DIR"
mkdir -p "$TOP/SOURCES" "$TOP/BUILD" "$TOP/RPMS" "$TOP/BUILDROOT" "$TOP/SPECS" "$TOP/SRPMS" "$OUT"
install -m 0755 "$BINARY" "$TOP/SOURCES/wire"
install -m 0644 "$ROOT/packaging/linux/wire.desktop" "$TOP/SOURCES/wire.desktop"
install -m 0644 "$ROOT/packaging/icons/wire.png" "$TOP/SOURCES/wire.png"
install -m 0644 "$ROOT/README.md" "$TOP/SOURCES/README.md"
install -m 0644 "$ROOT/internal/gui/assets/fonts/DEJAVU-LICENSE.txt" "$TOP/SOURCES/DEJAVU-LICENSE.txt"
gzip -9nc "$ROOT/packaging/man/wire.1" > "$TOP/SOURCES/wire.1.gz"
chmod 0644 "$TOP/SOURCES/wire.1.gz"

if ! rpmbuild -bb \
  --define "_topdir $TOP" \
  --define "wire_version $RPM_VERSION" \
  --define "wire_release $RPM_RELEASE" \
  --define "wire_buildarch $RPM_ARCH" \
  "$ROOT/packaging/rpm/wire.spec" >"$BUILD_DIR/rpmbuild.log" 2>&1; then
  cat "$BUILD_DIR/rpmbuild.log" >&2
  exit 1
fi

RPM_BUILT="$(find "$TOP/RPMS" -type f -name '*.rpm' -print -quit)"
if [[ -z "$RPM_BUILT" ]]; then
  echo "build-rpm: rpmbuild produced no package" >&2
  exit 1
fi
RPM_FILE="$OUT/wire-${VERSION}-${RPM_RELEASE}.${RPM_ARCH}.rpm"
cp "$RPM_BUILT" "$RPM_FILE"
echo "built $RPM_FILE"
