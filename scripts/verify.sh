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

# -e: a load error in a dependency must not stop the script here; see outside_broken.
own="$(go list -e "$@")" || { echo "VERIFY: FAIL (go list $*)"; exit 1; }
dirs="$(go list -e -f '{{.Dir}}' "$@")" || exit 1

# Prints the packages that cannot be loaded (missing import, import cycle, mixed package
# names); `go build` reports these without a package header. The last package of an import
# stack owns the error. In a cycle it also occurs earlier, and every package from there on
# is part of the cycle.
load_broken() {
  go list -e -f '{{define "s"}}{{range .ImportStack}}{{.Pkg}} {{end}}{{"\n"}}{{end}}{{with .Error}}{{template "s" .}}{{end}}{{range .DepsErrors}}{{template "s" .}}{{end}}' ./... 2>/dev/null |
    awk 'NF { for (i = 1; $i != $NF; i++); for (; i <= NF; i++) print $i }' | sort -u
}

# Prints the build errors if only packages outside yours are broken. Returns 1 if the
# failure is yours, or if no package owns it (a go.mod error). `go build` heads each
# package's compile errors with "# <import path>".
outside_broken() {
  local out broken
  out="$(go build ./... 2>&1)" && return 0
  broken="$(printf '%s\n' "${out}" | sed -n 's/^# \([^ ]*\).*/\1/p' | sort -u)"
  [ -n "${broken}" ] || broken="$(load_broken)"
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
run_gates() {
  local dir unformatted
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
  # The floor is explicit so that COVERAGE_MIN cannot lower it.
  COVERAGE_RACE=1 bash .claude/skills/coverage/coverage.sh "$*" 80 || fail="${fail} test/coverage"
}
run_gates "$@"

# A sibling can break or repair the build while the gates run, so only a fresh build
# counts. If it was repaired, the break may have caused your failures: run them again.
before="${outside}"
outside="$(outside_broken)" || { echo "VERIFY: FAIL (build)"; exit 1; }
if [ -n "${before}" ] && [ -z "${outside}" ] && [ -n "${fail}" ]; then
  echo "==> the build outside your packages was repaired; running the gates again"
  run_gates "$@"
  outside="$(outside_broken)" || { echo "VERIFY: FAIL (build)"; exit 1; }
fi
[ -z "${outside}" ] || blocked "${outside}"
[ -z "${fail}" ] || { echo "VERIFY: FAIL (${fail# })"; exit 1; }
echo "VERIFY: PASS"
