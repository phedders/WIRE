#!/usr/bin/env bash
# Build/update Debian (APT) and RPM package repositories for GitHub hosting.
#
# Usage: VERSION=x.y.z packaging/repo/build-package-repo.sh INCOMING_DIR SITE_DIR
#
# INCOMING_DIR contains the .deb and .rpm files to add (existing pool content
# in SITE_DIR is retained so older versions stay available). The generated
# repository layout is:
#   SITE_DIR/apt/...   APT flat dists/stable repository + pool/main/w/wire
#   SITE_DIR/rpm/...   per-architecture DNF/YUM repositories (x86_64, aarch64)
#   SITE_DIR/wire.repo DNF repo file
#   SITE_DIR/apt/wire.list APT source line
#   SITE_DIR/index.html usage instructions
#
# Base URL defaults to the GitHub Pages site for GITHUB_REPOSITORY
# (https://<owner>.github.io/<repo>); override with REPO_BASE_URL. Set
# GPG_PRIVATE_KEY (and optionally GPG_KEY_ID/GPG_PASSPHRASE) to sign the APT
# Release file and publish the public key.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
INCOMING="${1:?usage: build-package-repo.sh INCOMING_DIR SITE_DIR}"
SITE="${2:?usage: build-package-repo.sh INCOMING_DIR SITE_DIR}"
VERSION="${VERSION:-0.0.0}"
# GitHub Pages URL for the repository (https://<owner>.github.io/<repo>), unless
# REPO_BASE_URL overrides it.
if [[ -z "${REPO_BASE_URL:-}" ]]; then
  _repo="${GITHUB_REPOSITORY:-phedders/WIRE}"
  _owner="${_repo%%/*}"
  _name="${_repo#*/}"
  if [[ "${_name,,}" == "${_owner,,}.github.io" ]]; then
    BASE_URL="https://${_owner,,}.github.io"
  else
    BASE_URL="https://${_owner,,}.github.io/${_name}"
  fi
else
  BASE_URL="$REPO_BASE_URL"
fi
BASE_URL="${BASE_URL%/}"

[[ -d "$INCOMING" ]] || { echo "build-package-repo: incoming dir not found: $INCOMING" >&2; exit 1; }
for cmd in dpkg-scanpackages apt-ftparchive gzip createrepo_c; do
  command -v "$cmd" >/dev/null 2>&1 || { echo "build-package-repo: required tool missing: $cmd" >&2; exit 1; }
done

shopt -s nullglob
debs=("$INCOMING"/*.deb)
rpms=("$INCOMING"/*.rpm)
if [[ ${#debs[@]} -eq 0 ]]; then
  echo "build-package-repo: no .deb files in $INCOMING" >&2
  exit 1
fi
if [[ ${#rpms[@]} -eq 0 ]]; then
  echo "build-package-repo: no .rpm files in $INCOMING" >&2
  exit 1
fi

APT="$SITE/apt"
mkdir -p "$APT/pool/main/w/wire" "$APT/dists/stable/main/binary-amd64" "$APT/dists/stable/main/binary-arm64"
mkdir -p "$SITE/rpm/x86_64" "$SITE/rpm/aarch64"
touch "$SITE/.nojekyll"

for f in "${debs[@]}"; do
  [[ "$(basename "$f")" == wire_* ]] || continue
  cp -f "$f" "$APT/pool/main/w/wire/"
done
for f in "${rpms[@]}"; do
  base="$(basename "$f")"
  [[ "$base" == wire-* ]] || continue
  case "$base" in
    *.x86_64.rpm) cp -f "$f" "$SITE/rpm/x86_64/" ;;
    *.aarch64.rpm) cp -f "$f" "$SITE/rpm/aarch64/" ;;
    *) echo "build-package-repo: skipping RPM with unknown arch: $base" >&2 ;;
  esac
done

# ---- APT metadata ------------------------------------------------------------
for arch in amd64 arm64; do
  dir="$APT/dists/stable/main/binary-$arch"
  mkdir -p "$dir"
  (
    cd "$APT"
    dpkg-scanpackages --multiversion --arch "$arch" pool/main /dev/null > "dists/stable/main/binary-$arch/Packages"
  )
  gzip -9nc "$dir/Packages" > "$dir/Packages.gz"
done

tmp_release="$(mktemp)"
(
  cd "$APT"
  apt-ftparchive \
    -o APT::FTPArchive::Release::Origin=WIRE \
    -o APT::FTPArchive::Release::Label=WIRE \
    -o APT::FTPArchive::Release::Suite=stable \
    -o APT::FTPArchive::Release::Codename=stable \
    -o APT::FTPArchive::Release::Architectures="amd64 arm64" \
    -o APT::FTPArchive::Release::Components="main" \
    -o APT::FTPArchive::Release::Description="WIRE Debian/Ubuntu package repository" \
    release dists/stable > "$tmp_release"
)
chmod 0644 "$tmp_release"
mv "$tmp_release" "$APT/dists/stable/Release"

signed=false
if [[ -n "${GPG_PRIVATE_KEY:-}" ]]; then
  GNUPGHOME="$(mktemp -d)"
  export GNUPGHOME
  chmod 700 "$GNUPGHOME"
  printf '%s\n' "$GPG_PRIVATE_KEY" | gpg --batch --import >/dev/null 2>&1
  keyid="${GPG_KEY_ID:-}"
  if [[ -z "$keyid" ]]; then
    keyid="$(gpg --batch --with-colons --list-secret-keys | awk -F: '$1=="fpr" {print $10; exit}')"
  fi
  if [[ -z "$keyid" ]]; then
    echo "build-package-repo: GPG_PRIVATE_KEY did not contain a secret key" >&2
    exit 1
  fi
  sign_opts=(--batch --yes --local-user "$keyid")
  if [[ -n "${GPG_PASSPHRASE:-}" ]]; then
    passfile="$(mktemp)"
    chmod 600 "$passfile"
    printf '%s' "$GPG_PASSPHRASE" > "$passfile"
    sign_opts+=(--pinentry-mode loopback --passphrase-file "$passfile")
  fi
  gpg "${sign_opts[@]}" --digest-algo SHA256 --clearsign \
    -o "$APT/dists/stable/InRelease" "$APT/dists/stable/Release"
  gpg "${sign_opts[@]}" --armor --detach-sign \
    -o "$APT/dists/stable/Release.gpg" "$APT/dists/stable/Release"
  gpg --batch --armor --export "$keyid" > "$APT/wire-archive-keyring.asc"
  gpg --batch --export "$keyid" > "$APT/wire-archive-keyring.gpg"
  signed=true
  rm -f "${passfile:-}"
fi

if [[ "$signed" == true ]]; then
  cat > "$APT/wire.list" <<LIST
deb [signed-by=/usr/share/keyrings/wire-archive-keyring.gpg] $BASE_URL/apt stable main
LIST
else
  cat > "$APT/wire.list" <<LIST
deb [trusted=yes] $BASE_URL/apt stable main
LIST
fi

# ---- RPM metadata ------------------------------------------------------------
for arch in x86_64 aarch64; do
  rm -rf "$SITE/rpm/$arch/repodata"
  createrepo_c --quiet "$SITE/rpm/$arch"
done

cat > "$SITE/wire.repo" <<REPO
[wire]
name=WIRE
baseurl=$BASE_URL/rpm/\$basearch
enabled=1
gpgcheck=0
repo_gpgcheck=0
REPO

# ---- Landing page ------------------------------------------------------------
cat > "$SITE/index.html" <<HTML
<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>WIRE package repositories</title>
<style>body{font-family:system-ui,sans-serif;max-width:820px;margin:3rem auto;padding:0 1rem;line-height:1.5}pre{background:#f4f4f4;padding:1rem;overflow:auto}</style>
</head>
<body>
<h1>WIRE package repositories</h1>
<p>Current release: <strong>${VERSION}</strong> · <a href="https://github.com/${GITHUB_REPOSITORY:-phedders/WIRE}">GitHub repository</a></p>
<h2>Debian / Ubuntu (APT)</h2>
<pre>curl -fsSL $BASE_URL/apt/wire.list | sudo tee /etc/apt/sources.list.d/wire.list
sudo apt update
sudo apt install wire</pre>
$(if [[ "$signed" == true ]]; then
  echo '<p>Signed repository: first install the archive key with</p>'
  echo "<pre>curl -fsSL $BASE_URL/apt/wire-archive-keyring.gpg | sudo tee /usr/share/keyrings/wire-archive-keyring.gpg &gt;/dev/null</pre>"
else
  echo '<p>The APT repository is unsigned; the source line uses <code>[trusted=yes]</code>.</p>'
fi)
<h2>Fedora / RHEL-family (DNF/YUM)</h2>
<pre>sudo curl -fsSL -o /etc/yum.repos.d/wire.repo $BASE_URL/wire.repo
sudo dnf install wire</pre>
<p>The repo file uses <code>baseurl=$BASE_URL/rpm/\$basearch</code>; packages are unsigned (<code>gpgcheck=0</code>).</p>
</body>
</html>
HTML

echo "built package repositories in $SITE for WIRE $VERSION"
echo "  APT: $BASE_URL/apt stable main"
echo "  RPM: $BASE_URL/rpm/\$basearch"
echo "  versions: ${#debs[@]} deb(s), ${#rpms[@]} rpm(s) provided"
