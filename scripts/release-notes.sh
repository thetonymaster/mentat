#!/usr/bin/env bash
# Print the CHANGELOG.md section for a release tag: release-notes.sh v0.1.0 [changelog]
# A pre-release tag (v0.1.0-rc.1) gets the Unreleased section.
# Fails when the section is missing or empty, so a release never ships without notes.
set -euo pipefail

tag="${1:?usage: release-notes.sh <tag> [changelog]}"
changelog="${2:-CHANGELOG.md}"

if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "release tag: expected vMAJOR.MINOR.PATCH[-prerelease], got \"$tag\"" >&2
  exit 1
fi

section="${tag#v}"
if [[ "$section" == *-* ]]; then
  section="Unreleased"
fi
# index(), not a regex: the dots in a version must match literally.
notes="$(awk -v heading="## [$section]" '
  /^## / { found = (index($0, heading) == 1); next }
  found
' "$changelog")"

if [[ -z "${notes//[[:space:]]/}" ]]; then
  echo "$changelog: no notes under \"## [$section]\" for tag $tag" >&2
  exit 1
fi
printf '%s\n' "$notes"
