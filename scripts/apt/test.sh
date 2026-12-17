#!/usr/bin/env bash
# Test signatures and package selection without adding a source to the host.
set -euo pipefail
export LC_ALL=C
work=$(mktemp -d)
export GNUPGHOME=$work/gnupg
trap 'gpgconf --kill gpg-agent; rm -rf "$work"' EXIT
cp scripts/apt/{build,sign}.sh "$work/"
cd "$work"
mkdir -m 700 gnupg
gpg --batch --pinentry-mode loopback --passphrase '' --quick-generate-key 'Test only' rsa2048 sign 0
key=$(gpg --with-colons --list-keys | awk -F: '$1=="fpr" {print $10; exit}')
ssh-keygen -q -t ed25519 -N '' -f release
printf 'ferry %s\n' "$(cat release.pub)" > allowed_signers
mkdir assets
for arch in amd64 arm64; do
  printf '%s\n' "$arch" > ferry
  touch LICENSE THIRD_PARTY.txt
  python3 -m zipfile -c "assets/ferry-v1.2.3-linux-$arch.zip" ferry LICENSE THIRD_PARTY.txt
done
(cd assets && sha256sum ./*.zip | sed 's@  \./@  @' > SHA256SUMS)
ssh-keygen -Y sign -f release -n ferry-release assets/SHA256SUMS
bash build.sh v1.2.3 assets site
bash sign.sh site "$key"
sed "s@https://kulichevskiy.github.io/ferry@file:$work/site@" site/ferry.sources > local.sources
opts=(-o "Dir::Etc::sourcelist=$work/local.sources" -o Dir::Etc::sourceparts=-
      -o "Dir::State::lists=$work/lists" -o "Dir::Cache=$work/cache"
      -o APT::Update::Error-Mode=any -o Debug::NoLocking=1)
mkdir -p lists/partial cache
apt-get "${opts[@]}" update
for arch in amd64 arm64; do
  deb="site/pool/main/$arch/ferry_1.2.3_$arch.deb"
  test "$(dpkg-deb -f "$deb" Architecture)" = "$arch"
  dpkg-deb -x "$deb" "$arch"
  test -x "$arch/usr/bin/ferry"
  test "$(cat "$arch/usr/bin/ferry")" = "$arch"
done
apt-get "${opts[@]}" download ferry=1.2.3
cmp "ferry_1.2.3_$(dpkg --print-architecture).deb" "site/pool/main/$(dpkg --print-architecture)/ferry_1.2.3_$(dpkg --print-architecture).deb"
sed -i 's/^Label: Ferry$/Label: Modified/' site/dists/stable/InRelease
mkdir -p invalid/partial
if apt-get "${opts[@]}" -o "Dir::State::lists=$work/invalid" update; then
  echo 'Accepted a corrupt APT signature' >&2
  exit 1
fi
printf 'tamper' >> assets/ferry-v1.2.3-linux-amd64.zip
if bash build.sh v1.2.3 assets unsigned; then exit 1; fi
printf 'tamper' >> assets/SHA256SUMS
if bash build.sh v1.2.3 assets forged; then exit 1; fi
echo 'Verified both architectures and rejected modified inputs'
