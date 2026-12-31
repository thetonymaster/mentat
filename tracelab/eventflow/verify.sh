#!/usr/bin/env bash
# Proves the feature file can tell a working app from a broken one.
#   1. The healthy app must pass every scenario.
#   2. Each injected defect must fail the named scenario for the named reason.
#   3. A late consumer is caught in ledger mode, also behind a backlog: Mentat waits
#      until every message the broker routed for the run has been processed.
# Needs docker, go, jq and curl. Leaves the healthy stack running.
set -euo pipefail
cd "$(dirname "$0")"

tmp=$(mktemp -d)
bad=0
api_port=${API_PORT:-8090}
tempo_port=${TEMPO_PORT:-3210}

# The suite must reach the same stack the script deploys, so the config follows the
# same port overrides.
cfg="$tmp/mentat.yaml"
sed -e "s#\"http://localhost:8090/orders\"#\"http://localhost:${api_port}/orders\"#" \
  -e "s#\"http://localhost:8090\"#\"http://localhost:${api_port}\"#" \
  -e "s#\"http://localhost:3210\"#\"http://localhost:${tempo_port}\"#" mentat.yaml >"$cfg"
grep -q "\"http://localhost:${api_port}/orders\"" "$cfg" && grep -q "\"http://localhost:${api_port}\"" "$cfg" &&
  grep -q "\"http://localhost:${tempo_port}\"" "$cfg" ||
  { echo "verify.sh: could not point $cfg at API port $api_port and Tempo port $tempo_port"; exit 1; }

# deploy BUG: (re)create the services running with that defect.
deploy() {
  BUG="$1" docker compose up -d --wait >"$tmp/up.log" 2>&1 || { cat "$tmp/up.log"; exit 1; }
}
restore() {
  rc=$?
  trap - EXIT
  deploy ""
  rm -rf "$tmp"
  exit "$rc"
}
trap restore EXIT

# suite FEATURE [mentat flags]: run the feature file and leave the report in $tmp/report.json.
# Exit 1 only means "a scenario failed"; a missing report means Mentat itself broke.
suite() {
  local feature="$1"; shift
  rm -f "$tmp/report.json"
  "$tmp/mentat" run -concurrency 8 -report-json "$tmp/report.json" "$@" "$feature" >"$tmp/run.log" 2>&1 || true
  [[ -s "$tmp/report.json" ]] || { echo "mentat wrote no report:"; cat "$tmp/run.log"; exit 1; }
}
failed_tags() { jq -r '[.Scenarios[] | select(.Pass | not) | .Tags[0]] | join(" ")' "$tmp/report.json"; }
reason() { jq -r --arg t "$1" '.Scenarios[] | select(.Tags[0] == $t) | (.Reasons // []) | join("; ")' "$tmp/report.json"; }
check() { # check LABEL OK DETAIL
  if [[ "$2" == yes ]]; then printf 'ok    %-34s %s\n' "$1" "$3"
  else printf 'WRONG %-34s %s\n' "$1" "$3"; bad=1; fi
}

(cd ../.. && go build -o "$tmp/mentat" ./cmd/mentat)
docker compose build -q >"$tmp/build.log" 2>&1 || { cat "$tmp/build.log"; exit 1; }
deploy ""
until curl -fsS "http://localhost:${tempo_port}/ready" >/dev/null 2>&1; do sleep 1; done

suite features/orders.feature -config "$cfg"
[[ -z "$(failed_tags)" ]] && ok=yes || ok=no
check "healthy app passes" "$ok" "$(jq -r '"\(.Passed)/\(.Total) passed"' "$tmp/report.json") $(failed_tags)"
suite features/chain.feature -config "$cfg"
[[ -z "$(failed_tags)" ]] && ok=yes || ok=no
check "healthy chain.feature" "$ok" "$(jq -r '"\(.Passed)/\(.Total) passed"' "$tmp/report.json") $(failed_tags)"

# defect | scenario that must fail | text its failure must contain | run only that scenario
# | feature file (default features/orders.feature)
# slow_notify runs alone: each service handles one message at a time, so under load
# its 3s stalls add up and the other scenarios wait out the poll timeout.
while IFS='|' read -r bug tag want alone feature; do
  deploy "$bug"
  feature=${feature:-features/orders.feature}
  if [[ -n "$alone" ]]; then suite "$feature" -config "$cfg" -tags "$tag"; else suite "$feature" -config "$cfg"; fi
  got=$(reason "$tag")
  [[ "$got" == *"$want"* ]] && ok=yes || ok=no
  check "$bug" "$ok" "failed: $(failed_tags)"
  echo "        $tag: ${got:-passed}"
done <<'CASES'
accept_invalid|@invalid|status
oversell|@out_of_stock|stock.outcome=rejected}, found 0
no_compensation|@declined|span.name=stock.release}, found 0
no_dedupe|@redelivery|span.name=card.charge}, found 2
no_retry|@flaky_gateway|charge.outcome=timeout}, found 1
drop_poison|@dead_letter|span.name=dead_letter inventory.reserved, service.name=payment}, found 0
ship_unpaid|@declined|shipping
ship_unpaid|@happy|span.name=publish payment.captured
slow_notify|@happy|latency|alone
ship_unpaid|@chain_declined|forbidden service "shipping" was called||features/chain.feature
late_ship_unpaid|@chain_declined|forbidden service "shipping" was called|alone|features/chain.feature
oversell|@chain_rejected|{\"status\": \"rejected\"}" not a subset of got||features/chain.feature
CASES

# late_ship_unpaid ships 12s after taking the message. The witness records that the
# broker routed it to shipping, so the run waits until shipping has processed it
# and fails, idle or behind a backlog. Two earlier orders keep shipping busy ~24s.
deploy late_ship_unpaid
suite features/orders.feature -config "$cfg" -tags @declined
[[ "$(reason @declined)" == *shipping* ]] && ok=yes || ok=no
check "late_ship_unpaid, idle shipping" "$ok" "caught: $(reason @declined)"
for _ in 1 2; do
  curl -fsS -X POST -H 'Content-Type: application/json' \
    -d '{"sku":"widget","quantity":1,"card":"tok_declined"}' "http://localhost:${api_port}/orders" >/dev/null
done
suite features/orders.feature -config "$cfg" -tags @declined
# Behind the backlog the run ends either on the assertion or on the poll timeout
# naming shipping's open item; both name shipping. Any other failure proves nothing.
[[ "$(reason @declined)" == *shipping* ]] && ok=yes || ok=no
check "late_ship_unpaid, busy shipping" "$ok" "caught: $(reason @declined)"

exit "$bad"
