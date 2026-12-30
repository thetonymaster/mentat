#!/usr/bin/env bash
# Writes spec.json, the prompt, tools and incidents of the Normandy agent, for agent.py.
set -euo pipefail
cd "$(dirname "$0")"
here=$PWD
# Renamed into place, so that a run in progress never reads half a file.
tmp=$(mktemp "$here/.spec.XXXXXX")
trap 'rm -f "$tmp"' EXIT
(cd ../triagebot && mix compile --warnings-as-errors >/dev/null && mix run --no-compile "$here/export_spec.exs") >"$tmp"
jq -e '.services | length > 0' "$tmp" >/dev/null
mv "$tmp" spec.json
