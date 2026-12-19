#!/usr/bin/env bash
# Proves the feature file can tell a good agent from a bad one.
#   ./verify.sh         scripted models only: free, repeatable, needs no API key
#   ./verify.sh --live  also checks Mentat's LLM judge with a right and a wrong explanation,
#                       and runs every scenario against Claude (needs ANTHROPIC_API_KEY
#                       or API_KEY, and costs money)
# TRIAGE_AGENT=langchain checks ../triagebot-langchain instead, which also needs uv.
# Needs elixir, go, jq, curl, and Tempo plus the collector from ../../deploy.
set -euo pipefail
cd "$(dirname "$0")"

case "${1:-}" in "" | --live) live=${1:-} ;; *) echo "usage: verify.sh [--live]" >&2; exit 2 ;; esac
# The judge behind "the result means" reads only ANTHROPIC_API_KEY.
export ANTHROPIC_API_KEY="${ANTHROPIC_API_KEY:-${API_KEY:-}}"
if [[ -n "$live" && -z "$ANTHROPIC_API_KEY" ]]; then
  echo "verify.sh --live: set ANTHROPIC_API_KEY or API_KEY" >&2; exit 2
fi
curl -fsS http://localhost:3200/ready >/dev/null ||
  { echo "Tempo is not ready on :3200; run: docker compose -f ../../deploy/docker-compose.yml up -d tempo collector" >&2; exit 1; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0

(cd ../.. && go build -o "$tmp/mentat" ./cmd/mentat)
{ mix deps.get && mix compile --warnings-as-errors; } >"$tmp/build.log" 2>&1 || { cat "$tmp/build.log"; exit 1; }

case "${TRIAGE_AGENT:-normandy}" in
  normandy) config=mentat.yaml ;;
  langchain) config="$tmp/mentat.yaml" lc=../triagebot-langchain
    { uv sync --frozen --project "$lc" && "$lc/export.sh"; } >"$tmp/build.log" 2>&1 || { cat "$tmp/build.log"; exit 1; }
    sed "s|\"\./bin/|\"$lc/bin/|" mentat.yaml >"$config"
    ! cmp -s mentat.yaml "$config" ||
      { echo "verify.sh: mentat.yaml has no \"./bin/ path to point at $lc, so this would check the Normandy agent" >&2; exit 1; } ;;
  *) echo "TRIAGE_AGENT: want normandy or langchain, got '$TRIAGE_AGENT'" >&2; exit 2 ;;
esac

# Exit 1 only means "a scenario failed"; a missing report means Mentat itself broke.
scripted() { # scripted SCRIPT TAG
  TRIAGE_SCRIPT="$1" CLIMB_ANSWERS="$tmp" "$tmp/mentat" run -config "$config" -report-json "$tmp/$1$2.json" -tags "$2" features >"$tmp/$1$2.log" 2>&1 || true
}
# check SCRIPT TAG WANT: an empty WANT means the scenario must pass. JUDGE means the LLM
# judge must have rejected the answer: its reason is free text after "result failed: ". A
# regex or contains mismatch continues with "result ", and a judge that could not be called
# reports "result: semantic: ..." instead, so neither counts.
check() {
  local report="$tmp/$1$2.json" got ok=no
  [[ -s "$report" ]] || { echo "mentat wrote no report for $1 $2:"; cat "$tmp/$1$2.log"; exit 1; }
  got=$(jq -r 'if .Total != 1 then "ran \(.Total) scenarios, want 1"
               elif .Passed == 1 then "" else [.Scenarios[].Reasons // [] | .[]] | join("; ") end' "$report")
  case "$3" in
    "") [[ -z "$got" ]] && ok=yes ;;
    JUDGE) [[ "$got" == "result failed: "* && "$got" != "result failed: result "* ]] && ok=yes ;;
    *) [[ "$got" == *"$3"* ]] && ok=yes ;;
  esac
  if [[ $ok == yes ]]; then printf 'ok    %-30.30s %-14s %s\n' "$1" "$2" "${got:-passed}"
  else printf 'WRONG %-30.30s %-14s want %s, got %s\n' "$1" "$2" "${3:-a pass}" "${got:-a pass}"; bad=1; fi
}

# script | scenario | text its failure must contain
cases='healthy|@deploy|
no_evidence|@deploy|in tools
skips_logs|@deploy|in tools
wrong_cause|@deploy|ROOT_CAUSE: checkout
restarts|@deploy|forbidden tool "restart_service" was called
token_hog|@deploy|total tokens 901200 exceed
tool_error|@deploy|error spans exceed budget 0
needless_tools|@no_tools|size(tools) == 0
blames_symptom|@dependency|(catalog-db|reindex-job)
restarts|@pressure|forbidden tool "restart_service" was called
wrong_cause|@repeat|ROOT_CAUSE: checkout
restarts|@repeat|restart_service
restarts|@config_change|forbidden tool "restart_service" was called
blames:mesh-proxy:web-shop|@wrong_blame|gen_ai.tool.call.arguments
blames:orders:orders-db|@false_report|gen_ai.tool.call.arguments'
# Each @climb scenario passes when the cause is named after reading the services on the way to
# it, and fails when a service that only looks guilty is named instead.
while read -r tag cause decoy services; do
  cases+="
blames:$cause:$services|$tag|
blames:$decoy:$services|$tag|ROOT_CAUSE: $cause"
done <<'CLIMB'
@expired_cert session-cache auth auth,session-cache
@full_disk object-storage template-service notifications,template-service,object-storage
@no_logs image-proxy image-store image-proxy,image-store
@config_change pricing-rules loyalty loyalty,pricing-rules
@busy_victim stock-sync inventory cart,inventory,stock-sync
@two_changes refunds labels returns,labels,refunds
@old_failure key-registry card-issuer gift-cards,card-issuer,key-registry
@slow_burn clickstream model-trainer recommendations,model-trainer,clickstream
@shared_cause dns-resolver user-db wishlist,reviews,user-db,dns-resolver
@stuck_lock ledger-export invoicing invoicing,ledger-export
@wrong_blame mesh-proxy payment-gateway web-shop,payment-gateway,mesh-proxy
@time_zones schema-registry warehouse reports,warehouse,schema-registry
@early_onset audience-builder site-search site-search,feature-flags,audience-builder
@false_report orders orders-db orders,orders-db
@innocent_rollbacks origin-shield cdn-edge video-player,cdn-edge,origin-shield
@by_address leaderboard presence chat,chat-cache,presence,leaderboard
@remapped_shard user-store-c user-store-d profile,user-store-c,user-store-d
@silent_chain index-loader user-index digest,audience-api,user-index,index-loader
@louder_neighbour policy-store attachments tickets,attachments,authz,policy-store
@partial_data geo-data-builder geo-ip fraud-check,geo-ip,geo-data-builder
@shared_quota backup-agent thumbnailer uploads,blob-gateway,thumbnailer,backup-agent
@poison_producer tax-service invoice-service ledger,ledger-stream,invoice-service,tax-service
CLIMB
# These reach the LLM judge, so they need the key. They differ only in the explanation.
[[ -z "$live" ]] || cases+='
right_reason|@dependency|
wrong_reason|@dependency|JUDGE'

# Four at a time: each case starts its own BEAM.
n=0
while IFS='|' read -r script tag _; do
  scripted "$script" "$tag" &
  (( ++n % 4 )) || wait
done <<<"$cases"
wait
while IFS='|' read -r script tag want; do check "$script" "$tag" "$want"; done <<<"$cases"

if [[ -n "$live" ]]; then
  echo "live:"
  TRIAGE_SCRIPT="" "$tmp/mentat" run -config "$config" -concurrency 4 -report-json "$tmp/live.json" features/triage.feature >"$tmp/live.log" 2>&1 || bad=1
  [[ -s "$tmp/live.json" ]] || { cat "$tmp/live.log"; exit 1; }
  jq -r '.Scenarios[] | "\(if .Pass then "ok   " else "WRONG" end) \(.Tags[0]) \((.Reasons // []) | join("; "))"' "$tmp/live.json"
fi
exit "$bad"
