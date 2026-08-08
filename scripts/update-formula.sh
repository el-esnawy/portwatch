#!/usr/bin/env bash
# Point Formula/portwatch.rb at a tag and refresh its checksum.
#
#   scripts/update-formula.sh v0.1.0
#
# Only needed for the source-build formula. Released binaries are published to
# the tap by GoReleaser, which computes its own checksums.
set -euo pipefail

tag="${1:?usage: update-formula.sh <tag>}"
repo="el-esnawy/portwatch"
url="https://github.com/${repo}/archive/refs/tags/${tag}.tar.gz"
formula="$(dirname "$0")/../Formula/portwatch.rb"

echo "fetching ${url}"
sha="$(curl -fsSL "$url" | shasum -a 256 | cut -d' ' -f1)"
echo "sha256 ${sha}"

/usr/bin/sed -i '' \
  -e "s|url \".*\"|url \"${url}\"|" \
  -e "s|sha256 \".*\"|sha256 \"${sha}\"|" \
  "$formula"

echo "updated ${formula}"
