#!/usr/bin/env bash
# Tag the next version and push it, if the commits since the last tag call for one.
# Run by .github/workflows/auto-tag.yml on an up-to-date main. Writes tag=<tag> to
# $GITHUB_OUTPUT only after a tag has been pushed.
set -euo pipefail

next="$(cog bump --auto --dry-run 2>&1)" || {
  echo "cog could not calculate the next version: $next" >&2
  exit 1
}
if [[ "$next" == *"No conventional commits for your repository that required a bump"* ]]; then
  echo "::notice::no feat, fix or breaking commit since the last tag: nothing to release"
  exit 0
fi
if [[ ! "$next" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "cog bump --dry-run: expected a version such as v0.1.0, got \"$next\"" >&2
  exit 1
fi

# Checked before the bump, because cog 7.0.0 panics when its changelog hook fails. A
# pre-release tag makes release-notes.sh read the Unreleased section. Plugin-only changes
# land here: they bump the version but have no notes in this changelog.
if ! scripts/release-notes.sh "$next-check" >/dev/null; then
  echo "::warning::$next is due, but CHANGELOG.md has no Unreleased notes: not tagged"
  exit 0
fi

cog bump --auto
git push --atomic origin main "$next"
echo "tag=$next" >>"$GITHUB_OUTPUT"
