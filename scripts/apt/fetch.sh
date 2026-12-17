#!/usr/bin/env bash
# Resolve the latest stable release even when retrying an older workflow run.
set -euo pipefail
assets=${1:?new release directory}
tag=$(gh api repos/kulichevskiy/ferry/releases/latest --jq .tag_name)
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || exit 2
mkdir "$assets"
for name in SHA256SUMS SHA256SUMS.sig "ferry-$tag-linux-amd64.zip" "ferry-$tag-linux-arm64.zip"; do
  curl -q --proto '=https' -fsSL --retry 3 \
    "https://github.com/kulichevskiy/ferry/releases/download/$tag/$name" -o "$assets/$name"
done
printf '%s\n' "$tag"
