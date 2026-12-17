#!/usr/bin/env bash
# Sign only the prepared index. The signing key stays out of the web root.
set -euo pipefail
: "${GNUPGHOME:?use an isolated GnuPG directory}"
fingerprint=${2:?expected signing fingerprint}
[[ "$fingerprint" =~ ^[A-F0-9]{40}$ ]] || exit 2
cd "${1:?APT tree}"

key=$(gpg --batch --armor --export "$fingerprint")
test -n "$key"
cat > ferry.sources <<'EOF'
Types: deb
URIs: https://kulichevskiy.github.io/ferry
Suites: stable
Components: main
Architectures: amd64 arm64
Signed-By:
EOF
# Deb822 encodes an empty continuation line as a single indented dot.
printf '%s\n' "$key" | sed -e 's/^$/./' -e 's/^/ /' >> ferry.sources

cd dists/stable
gpg --batch --local-user "$fingerprint" --digest-algo SHA256 --clearsign --output InRelease Release
gpg --batch --local-user "$fingerprint" --digest-algo SHA256 --armor --detach-sign Release
gpg --batch --verify InRelease
gpg --batch --verify Release.asc Release
mv Release.asc Release.gpg
