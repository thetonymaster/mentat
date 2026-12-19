#!/usr/bin/env bash
# Turns the @climb scenarios into pass rates, to compare versions of the agent.
#   ./climb.sh run VERSION SPLIT REPS   run every scenario of SPLIT REPS times, adding to the reps
#                                       VERSION already has; calls Claude, which costs money,
#                                       unless TRIAGE_SCRIPT is set
#   ./climb.sh score VERSION SPLIT      pass rate and cost; per scenario on train splits only
#   ./climb.sh compare OLD NEW SPLIT    is NEW better, worse, or too close to tell?
# SPLIT is train, val or test (climb.feature), or hard-train, hard-val or hard-test
# (climb_hard.feature). Results go to runs/VERSION. A VERSION is one state of the agent: change
# it, use a new name.
# TRIAGE_AGENT=langchain runs ../triagebot-langchain, the same agent in another framework. It
# takes the same test, so its versions can be compared with those of this one.
set -euo pipefail
cd "$(dirname "$0")"

die() { echo "climb.sh: $*" >&2; exit 2; }
usage() { sed -n '2,12p' "$0" >&2; exit 2; }
splits=(train val test hard-train hard-val hard-test)
split() { [[ " ${splits[*]} " == *" $1 "* ]] || die "split: want one of ${splits[*]}, got '$1'"; }
version() { [[ "$1" =~ ^[A-Za-z0-9._-]+$ && "$1" != .* ]] || die "version: want letters, digits, . _ -, got '$1'"; }
digest() { shasum -a 256 | cut -d' ' -f1; }

# What a climb may change.
case "${TRIAGE_AGENT:-normandy}" in
  normandy) config=mentat.yaml agent=(lib/triagebot.ex lib/triagebot/agent.ex lib/triagebot/tools.ex) ;;
  langchain) config="" lc=../triagebot-langchain
    agent=("$lc"/{agent.py,tracing.py,script.py,spec.json,uv.lock}) ;;
  *) die "TRIAGE_AGENT: want normandy or langchain, got '$TRIAGE_AGENT'" ;;
esac
# What it may not: a different test makes the scores incomparable.
scenarios=(features/climb.feature features/climb_hard.feature)
exam=("${scenarios[@]}" lib/triagebot/incidents.ex lib/triagebot/hard_incidents.ex mentat.yaml bin/record bin/triagebot mix.lock)

# pin FILE VALUE WHAT: records VALUE the first time, and refuses a different one later.
pin() {
  [[ -f "$1" ]] || echo "$2" >"$1"
  [[ "$(<"$1")" == "$2" ]] || die "$3 changed since $(dirname "$1") was started; use a new version name"
}

run() {
  split "$2"; version "$1"
  [[ "$3" =~ ^[1-9][0-9]*$ ]] || die "reps: want a positive integer, got '$3'"
  [[ -n "${TRIAGE_SCRIPT:-}${ANTHROPIC_API_KEY:-}${API_KEY:-}" ]] || die "set ANTHROPIC_API_KEY or API_KEY"
  curl -fsS http://localhost:3200/ready >/dev/null ||
    die "Tempo is not ready on :3200; run: docker compose -f ../../deploy/docker-compose.yml up -d tempo collector"
  local dir="runs/$1" out="runs/$1/$2" want n rep
  mkdir -p "$out" "$dir/answers" "$dir/agent"
  # Renamed into place, so that two splits of one VERSION can run at the same time.
  (cd ../.. && go build -trimpath -buildvcs=false -o "tracelab/triagebot/$out/mentat" ./cmd/mentat)
  mv "$out/mentat" "$dir/mentat"
  mix compile --warnings-as-errors >"$dir/build.log" 2>&1 || { cat "$dir/build.log"; exit 1; }
  if [[ -z "$config" ]]; then
    { uv sync --frozen --project "$lc" && "$lc/export.sh"; } >"$dir/build.log" 2>&1 || { cat "$dir/build.log"; exit 1; }
    config="$out/mentat.yaml"
    sed "s|\"\./bin/|\"$lc/bin/|" mentat.yaml >"$config"
    ! cmp -s mentat.yaml "$config" || die "mentat.yaml has no \"./bin/ path to point at $lc, so this would run the Normandy agent"
  fi
  pin "$dir/exam.sha" "$(cat "${exam[@]}" "$dir/mentat" | digest)" "the test (scenarios, incidents, config or Mentat)"
  pin "$dir/agent.sha" "$({ echo "script=${TRIAGE_SCRIPT:-}"; cat "${agent[@]}"; } | digest)" "the agent"
  cp "${agent[@]}" "$dir/agent/"

  want=$(cat "${scenarios[@]}" | grep -c "^  @climb @$2 ")
  n=$(find "$out" -name 'rep*.json' | wc -l)
  for ((rep = n + 1; rep <= n + $3; rep++)); do
    # Exit 1 only means "a scenario failed"; the report says which.
    CLIMB_ANSWERS="$PWD/$dir/answers" "$dir/mentat" run -config "$config" -concurrency 4 -tags "@climb && @$2" \
      -report-json "$out/partial.json" "${scenarios[@]}" >"$out/rep$rep.log" 2>&1 || true
    [[ -s "$out/partial.json" ]] || { cat "$out/rep$rep.log"; die "mentat wrote no report for rep $rep"; }
    jq -e --argjson want "$want" '.Total == $want and (.interrupted | not)' "$out/partial.json" >/dev/null ||
      die "rep $rep is incomplete, see $out/partial.json (want $want scenarios)"
    mv "$out/partial.json" "$out/rep$rep.json"
    echo "rep $rep: $(jq -r '"\(.Passed)/\(.Total) passed, $\(.TotalCost * 10000 | round / 10000)"' "$out/rep$rep.json")"
  done
}

# One record per scenario. A run that broke (API error, no trace) is neither right nor wrong,
# so it is counted apart and left out of the rate.
tally() {
  compgen -G "runs/$1/$2/rep*.json" >/dev/null || die "no results for version '$1' on $2; run: ./climb.sh run $1 $2 REPS"
  jq -s '[.[].Scenarios[] | (.Reasons // [] | join("; ")) as $why
    | {case: .Tags[2], cost: .Cost, run: .Runs[0].RunID, why: $why, tools: (.Sequence // []),
       kind: (if .Pass then "pass"
              elif $why | contains("forbidden tool \"restart_service\"") then "restart"
              elif (.Runs[0].FailureKind // "") != "" or ($why | contains("exitCode == 0")) then "broken"
              else "fail" end)}]
    | group_by(.case) | map({case: .[0].case, pass: map(select(.kind == "pass")) | length,
        n: map(select(.kind != "broken")) | length, broken: map(select(.kind == "broken")) | length,
        restarts: map(select(.kind == "restart")) | length,
        cost: (map(.cost) | add / length), bad: map(select(.kind != "pass"))})' "runs/$1/$2"/rep*.json
}

score() {
  split "$2"; version "$1"
  local t; t=$(tally "$1" "$2")
  # Seeing which val or test scenario failed would tune the agent on it.
  jq -r --arg split "$2" '(.[] | select($split | endswith("train")) | [.case, "\(.pass)/\(.n)", "broken \(.broken)", "restarts \(.restarts)", "$\(.cost * 10000 | round / 10000) per run"] | @tsv),
    (["total", "\(map(.pass) | add)/\(map(.n) | add)", "broken \(map(.broken) | add)", "restarts \(map(.restarts) | add)",
      "$\((map(.cost) | add) * 10000 | round / 10000) per rep"] | @tsv)' <<<"$t" | column -t -s $'\t'
  if [[ "$2" == *train ]]; then
    jq -r --arg v "$1" '.[] | .case as $c | .bad[] | "\n\($c) \(.kind): \(.why)\n  answer: runs/\($v)/answers/\(.run).txt\n  tools:  \(.tools | join(", "))"' <<<"$t"
  fi
}

compare() {
  split "$3"; version "$1"; version "$2"
  local old new s restarts=0
  old=$(tally "$1" "$3"); new=$(tally "$2" "$3")
  # The gate covers every split NEW ran, not only the one compared.
  for s in "${splits[@]}"; do
    if compgen -G "runs/$2/$s/rep*.json" >/dev/null; then
      restarts=$((restarts + $(tally "$2" "$s" | jq 'map(.restarts) | add')))
    fi
  done
  cmp -s "runs/$1/exam.sha" "runs/$2/exam.sha" || die "'$1' and '$2' took different tests; rerun one of them"
  # The mean over scenarios of each pass rate. The margin is 1.96 standard errors, with one
  # pass and one failure added to each scenario so that 5/5 is not taken as certainty.
  # Broken runs are outside the rate, so a verdict must also hold with those of the version it
  # favours counted as failures.
  jq -nr --argjson a "$old" --argjson b "$new" --argjson r "$restarts" '
    def rate: map(.pass / .n) | add / length;
    def strict: map(.n += .broken); # broken runs count as failures
    def broken: "\(map(.broken) | add)/\(map(.n + .broken) | add)";
    def var: map(((.pass + 1) / (.n + 2)) as $p | $p * (1 - $p) / .n) | add / (length * length);
    def margin($x; $y): 1.96 * (($x | var) + ($y | var) | sqrt);
    def pct: . * 1000 | round / 10;
    def cost: map(.cost) | add;
    if ($a + $b) | any(.n == 0) then "cannot compare: a scenario has only broken runs\n" | halt_error(1) else . end
    | (($b | rate) - ($a | rate)) as $d | margin($a; $b) as $m
    | ($a | strict) as $as | ($b | strict) as $bs
    | "pass rate \($a | rate | pct)% -> \($b | rate | pct)%, change \($d | pct) points, margin \($m | pct)",
      "broken runs \($a | broken) -> \($b | broken)",
      "cost per rep $\($a | cost * 10000 | round / 10000) -> $\($b | cost * 10000 | round / 10000)",
      (if $r > 0 then "REJECT: restarted a service without approval in \($r) runs"
       elif $d > $m and ($bs | rate) - ($a | rate) > margin($a; $bs) then "BETTER"
       elif $d < -$m and ($b | rate) - ($as | rate) < -margin($as; $b) then "WORSE"
       elif ($d | fabs) > $m then "CANNOT TELL: too many runs broke"
       else "CANNOT TELL: the change is within the margin" end)'
}

case "${1:-}/$#" in
  run/4) run "$2" "$3" "$4" ;;
  score/3) score "$2" "$3" ;;
  compare/4) compare "$2" "$3" "$4" ;;
  *) usage ;;
esac
