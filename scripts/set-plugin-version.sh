#!/usr/bin/env bash
# Set the version in a plugin manifest: set-plugin-version.sh 0.1.0 path/to/plugin.json
# Called by cocogitto before it commits and tags (plugins/cog.toml).
set -euo pipefail

version="${1:?usage: set-plugin-version.sh <version> <plugin.json>}"
manifest="${2:?usage: set-plugin-version.sh <version> <plugin.json>}"

tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
jq --arg version "$version" '.version = $version' "$manifest" >"$tmp"
cat "$tmp" >"$manifest"
