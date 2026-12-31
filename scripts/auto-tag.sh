#!/usr/bin/env bash
# Tag the next version and push it, if the commits since the last tag call for one:
#   auto-tag.sh mentat   the binaries, v* tags
#   auto-tag.sh plugin   the skills plugin, mentat--v* tags
# Run by .github/workflows/auto-tag.yml on an up-to-date main. Writes tag=<tag> to
# $GITHUB_OUTPUT only after a tag has been pushed.
set -euo pipefail

case "${1:-}" in
mentat)
  bump=(cog bump --auto)
  prefix=""
  changelog="CHANGELOG.md"
  ;;
plugin)
  bump=(cog --config plugins/cog.toml bump --auto --package mentat)
  prefix="mentat--"
  changelog="plugins/mentat/CHANGELOG.md"
  ;;
*)
  echo "usage: auto-tag.sh mentat|plugin, got \"${1:-}\"" >&2
  exit 2
  ;;
esac

# cog 7.0.0 words "nothing to bump" in three ways, and for a package whose files no commit
# touched it also exits 1. So look at the message before the status.
status=0
next="$("${bump[@]}" --dry-run 2>&1)" || status=$?
if [[ "$next" == *"No conventional commit"* ]]; then
  echo "::notice::$1: no feat, fix or breaking commit since the last tag: nothing to release"
  exit 0
fi
version="${next#"$prefix"}"
if [[ "$status" -ne 0 || "$next" != "$prefix$version" || ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "cog bump --dry-run: expected a tag such as ${prefix}v0.1.0, got exit $status and \"$next\"" >&2
  exit 1
fi

# Checked before the bump, because cog 7.0.0 panics when its changelog hook fails. A
# pre-release tag makes release-notes.sh read the Unreleased section. For the binaries,
# plugin-only changes land here: they bump the version but have no notes in CHANGELOG.md.
if ! scripts/release-notes.sh "$version-check" "$changelog" >/dev/null; then
  echo "::warning::$next is due, but $changelog has no Unreleased notes: not tagged"
  exit 0
fi

"${bump[@]}"
git push --atomic origin main "$next"
echo "tag=$next" >>"$GITHUB_OUTPUT"
