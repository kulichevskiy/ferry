#!/usr/bin/env bash
# Build the unsigned APT tree from an authenticated Ferry release.
set -euo pipefail
export LC_ALL=C

tag=${1:?expected vX.Y.Z}
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
version=${tag#v}
assets=$(realpath "${2:?release directory}")
out=${3:?new output directory}
here=$(dirname "$(realpath "$0")")
ssh-keygen -Y verify -f "$here/allowed_signers" -I ferry -n ferry-release \
  -s "$assets/SHA256SUMS.sig" < "$assets/SHA256SUMS"

mkdir "$out"
cd "$out"
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
# Stable mtimes on a retry for an already released package.
export SOURCE_DATE_EPOCH=1577836800
for arch in amd64 arm64; do
  archive=ferry-$tag-linux-$arch.zip
  digest=$(sha256sum < "$assets/$archive")
  grep -Fxq "${digest%% *}  $archive" "$assets/SHA256SUMS" || {
    echo "Missing or incorrect signed digest for $archive" >&2
    exit 1
  }
  root=$stage/$arch
  doc=$root/usr/share/doc/ferry
  mkdir -p "$root/DEBIAN" "$root/usr/bin" "$doc"
  unzip -p "$assets/$archive" ferry > "$root/usr/bin/ferry"
  chmod 755 "$root/usr/bin/ferry"
  unzip -p "$assets/$archive" LICENSE > "$doc/copyright"
  unzip -p "$assets/$archive" THIRD_PARTY.txt > "$doc/THIRD_PARTY.txt"
  cat > "$root/DEBIAN/control" <<EOF
Package: ferry
Version: $version
Section: utils
Priority: optional
Architecture: $arch
Maintainer: Ferry maintainers <packages@users.noreply.github.com>
Homepage: https://github.com/kulichevskiy/ferry
Recommends: openssh-client
Description: Sync folders between computers over Tailscale or SSH
 Ferry exchanges local copies of files and supports offline edits.
EOF
  pool=pool/main/$arch
  index=dists/stable/main/binary-$arch
  mkdir -p "$pool" "$index"
  dpkg-deb --build --root-owner-group -Zxz "$root" "$pool/"
  apt-ftparchive packages "$pool" > "$index/Packages"
  gzip -n -c "$index/Packages" > "$index/Packages.gz"
done

apt-ftparchive \
  -o APT::FTPArchive::Release::Origin=Ferry \
  -o APT::FTPArchive::Release::Label=Ferry \
  -o APT::FTPArchive::Release::Suite=stable \
  -o APT::FTPArchive::Release::Codename=stable \
  -o APT::FTPArchive::Release::Architectures="amd64 arm64" \
  -o APT::FTPArchive::Release::Components=main \
  release dists/stable > "$stage/Release"
mv "$stage/Release" dists/stable/
printf '%s\n' "$tag" > version.txt
printf '%s\n' '<!doctype html><title>Ferry APT</title><a href="https://github.com/kulichevskiy/ferry/blob/main/docs/guide.md#apt">Install Ferry</a>' > index.html
