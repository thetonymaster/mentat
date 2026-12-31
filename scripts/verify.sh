#!/usr/bin/env bash
# Verify only the packages you own, so that agents sharing a working tree do not
# read each other's half-finished edits as their own failures.
# Usage: scripts/verify.sh <package> [<package>...]   e.g. scripts/verify.sh ./internal/cel
#
# The last line is the verdict:
#   VERIFY: PASS     (exit 0)  your packages pass every gate and the module builds
#   VERIFY: FAIL     (exit 1)  a gate failed in your packages
#   VERIFY: BLOCKED  (exit 3)  a package outside yours does not build
# This does not replace `task ci`, which checks the whole module.
set -uo pipefail

if [ "$#" -eq 0 ]; then
  echo "verify.sh: no packages given; name the ones you own, e.g. ./internal/cel" >&2
  exit 2
fi
cd "$(dirname "$0")/.." || exit 2

own="$(go list "$@")" || { echo "VERIFY: FAIL (go list $*)"; exit 1; }
dirs="$(go list -f '{{.Dir}}' "$@")" || exit 1

# Prints the packages outside yours that do not build. `go build` heads each broken
# package's errors with "# <import path>". Returns 1 if the failure is yours.
outside_broken() {
  local out broken
  out="$(go build ./... 2>&1)" && return 0
  broken="$(printf '%s\n' "${out}" | sed -n 's/^# \([^ ]*\).*/\1/p' | sort -u)"
  if [ -z "${broken}" ] || grep -qxF "${own}" <<<"${broken}"; then
    printf '%s\n' "${out}" >&2
    return 1
  fi
  printf '%s\n' "${out}"
}

blocked() {
  printf '%s\n' "$1"
  echo "Either you changed an API that these packages use, or another agent is editing them."
  [ -z "${fail}" ] || echo "Gates that failed in your packages, perhaps for that reason:${fail}"
  echo "VERIFY: BLOCKED (a package outside yours does not build)"
  exit 3
}

echo "==> build"
outside="$(outside_broken)" || { echo "VERIFY: FAIL (build)"; exit 1; }

fail=""
echo "==> gofmt"
while IFS= read -r dir; do
  unformatted="$(gofmt -l "${dir}"/*.go)" || fail="${fail} gofmt"
  [ -z "${unformatted}" ] || { printf '%s\n' "${unformatted}"; fail="${fail} gofmt"; }
done <<<"${dirs}"

echo "==> vet"
go vet "$@" || fail="${fail} vet"
echo "==> lint"
task lint -- "$@" || fail="${fail} lint"
COVERAGE_RACE=1 bash .claude/skills/coverage/coverage.sh "$*" || fail="${fail} test/coverage"

# A sibling can break the build after the first check, so look again before blaming you.
[ -n "${outside}" ] || outside="$(outside_broken)" || { echo "VERIFY: FAIL (build)"; exit 1; }
[ -z "${outside}" ] || blocked "${outside}"
[ -z "${fail}" ] || { echo "VERIFY: FAIL (${fail# })"; exit 1; }
echo "VERIFY: PASS"
