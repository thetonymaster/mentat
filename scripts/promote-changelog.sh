#!/usr/bin/env bash
# Move the Unreleased notes under a new version: promote-changelog.sh 0.1.0 [changelog]
# Called by cocogitto before it commits and tags (cog.toml).
set -euo pipefail

version="${1:?usage: promote-changelog.sh <version> [changelog]}"
changelog="${2:-CHANGELOG.md}"
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# A pre-release publishes the Unreleased notes and leaves them for the final version.
if [[ "$version" == *-* ]]; then
  "$here/release-notes.sh" "v$version" "$changelog" >/dev/null
  exit 0
fi

if grep -qF "## [$version]" "$changelog"; then
  echo "$changelog: already has a \"## [$version]\" section" >&2
  exit 1
fi

tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
awk -v heading="## [$version] - $(date +%F)" '
  { print }
  $0 == "## [Unreleased]" { print ""; print heading }
' "$changelog" >"$tmp"
if ! "$here/release-notes.sh" "v$version" "$tmp" >/dev/null 2>&1; then
  echo "$changelog: no notes under \"## [Unreleased]\" to release as $version" >&2
  exit 1
fi
cat "$tmp" >"$changelog"
