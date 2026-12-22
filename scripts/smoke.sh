#!/usr/bin/env bash
# Exercise the built binary against a fresh database. Never echo or pass keys in argv.
set -euo pipefail
umask 077
tmp=$(mktemp -d)
[[ ${1:-tcp} == tcp || ${1:-tcp} == unix ]]
pid=
curl_opts=()
endpoint=()
stop_server() {
  if [[ -n "$pid" ]]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid"
    pid=
  fi
}
cleanup() {
  stop_server || true
  rm -f "$tmp"/{db,db-wal,db-shm,log,response,api.sock,reader.token}
  rmdir "$tmp"
}
trap cleanup EXIT
run_cli() { ./wallcheck -db "$tmp/db" "$@"; }
start_server() {
  : >"$tmp/log"
  endpoint=(-listen 127.0.0.1:0)
  if [[ ${1:-} == unix ]]; then
    endpoint=(-socket "$tmp/api.sock")
    curl_opts=(--unix-socket "$tmp/api.sock")
  fi
  ./wallcheck -db "$tmp/db" "${endpoint[@]}" serve 2>"$tmp/log" &
  pid=$!
  for attempt in {1..100}; do
    addr=$(awk '/listening on /{print $NF}' "$tmp/log")
    if [[ -n "$addr" ]]; then
      if [[ ${1:-} == unix ]]; then
        base="http://localhost"
        [[ $(stat -c %a "$addr") == 660 ]]
      else
        base="http://$addr"
        endpoint=(-listen "$addr")
      fi
      if curl -q --noproxy '*' "${curl_opts[@]}" --max-time 2 -fsS "$base/healthz" >/dev/null; then return; fi
    fi
    sleep 0.05
  done
  cat "$tmp/log" >&2
  exit 1
}
request() {
  local status
  status=$(printf 'Authorization: Bearer %s\n' "$1" | curl -q --noproxy '*' "${curl_opts[@]}" --max-time 10 -sS \
    -H @- -H 'Content-Type: application/json' -X "$2" --data-binary "${5-}" \
    -o "$tmp/response" -w '%{http_code}' "$base/v1/$3")
  if [[ "$status" != "$4" ]]; then
    echo "Expected $4 for $2 $3, got $status" >&2
    cat "$tmp/response" >&2
    exit 1
  fi
}
admin=$(run_cli add-admin policy policy@firm.example)
owner=$(run_cli add owner owner@firm.example)
reader=$(run_cli add reader reader@firm.example)
run_cli team deal owner reader
start_server "${1:-tcp}"

# A real team publishes a decision, reviews the answer, then withdraws it.
request "$admin" PUT brain/spaces/ops 200 '{"name":"Operations","team":"deal","steward":"owner","expected_version":0}'
decision='Who approves Atlas rollbacks?'
expires=$(($(date +%s)+3600))
request "$owner" PUT brain/spaces/ops/sources/wiki/atlas 200 "{\"revision\":1,\"kind\":\"runbook\",\"title\":\"Atlas rollbacks\",\"body\":\"The incident commander approves Atlas rollbacks.\",\"expires_at\":$expires}"
source_id=$(jq -er .id "$tmp/response")
request "$admin" GET "brain/sources/$source_id" 404
printf '%s\n' "$reader" | ./company-brain "${endpoint[@]}" research "$decision" | jq -e '.status=="evidence" and .evidence[0].passage==1'
request "$reader" POST brain/memories 200 "{\"source\":\"$source_id\",\"revision\":1,\"passage\":1,\"question\":\"$decision\",\"answer\":\"The incident commander.\"}"
memory_id=$(jq -er .id "$tmp/response")
request "$owner" PUT "brain/memories/$memory_id" 200 '{"state":"approved","revision":1}'
printf '%s\n' "$reader" | ./company-brain "${endpoint[@]}" research "$decision" | jq -e '.status=="reviewed" and .answer=="The incident commander."'
request "$owner" PUT brain/spaces/ops/sources/wiki/atlas 200 '{"withdraw":true,"revision":2}'
printf '%s\n' "$reader" | ./company-brain "${endpoint[@]}" research "$decision" | jq -e '.status=="insufficient" and .evidence==[]'

for matter in A B; do
  request "$admin" PUT "matters/$matter" 200 '{"name":"Deal","client":"Example"}'
  request "$admin" PUT "matters/$matter/wall" 200 '{"mode":"open","emails":[],"expected_version":0}'
done
request "$owner" POST resources 200 '{"matter":"B","kind":"file","title":"Precedent","body":"Review takes 45 days."}'
file=$(jq -er .id "$tmp/response")
request "$owner" POST resources 200 "$(jq -nc --arg id "$file" '{matter:"A",kind:"chat",title:"Summary",body:"45 days",sources:[$id]}')"
chat=$(jq -er .id "$tmp/response")
request "$owner" PUT "resources/$chat/shares/user/reader" 200
request "$reader" GET "resources/$chat" 200
jq -e '.body=="45 days"' "$tmp/response" >/dev/null
echo '200  Reader opens a directly shared chat'
request "$owner" PUT "resources/$chat/events/review" 200 '{"day":"2026-06-01","minutes":30}'
request "$reader" POST analytics/query 403 '{"question":"Total minutes by matter?"}'
request "$admin" PUT analytics/catalog/worklog 200 '{"columns":["minutes","matter","day","month"],"expected_version":0}'
for person in owner reader; do
  request "$admin" PUT "analytics/grants/worklog/$person" 200 '{"ttl_seconds":600,"version":1}'
done
verified='{"metric":"logged_minutes","group_by":"month","from":"2026-06-01","to":"2026-06-30","require_verified":true}'
request "$reader" POST analytics/query 409 "$verified"
request "$owner" PUT "resources/$chat/work-check" 200 '{"through":"2026-06-30","events":1,"minutes":30}'
jq -e '.matched' "$tmp/response" >/dev/null
request "$reader" POST analytics/query 200 "$verified"
jq -e '.rows == [{"group":"2026-06","value":30}] and .provenance.quality=="reconciled" and .provenance.metric.id=="logged_minutes"' "$tmp/response" >/dev/null
echo '200  The verified monthly metric requires a matching owner check'
question='{"question":"How much time is recorded?"}'
request "$reader" POST analytics/query 409 "$question"
request "$admin" GET analytics/domains 200
# Synthetic release fixture only. In production a human reviews the proposed bundle.
approval=$(jq -ce '.[]|select(.bundle.id=="effort")|{revision:.bundle.revision,expected_version:.bundle.review_version,approve:true}' "$tmp/response")
request "$admin" PUT analytics/domains/effort 200 "$approval"
request "$reader" POST analytics/knowledge 200 '{"question":"Split effort quarterly","limit":1}'
jq -e '.action=="insufficient_evidence" and .items==[]' "$tmp/response" >/dev/null
request "$reader" POST analytics/knowledge 200 '{"question":"Break down effort by matter","limit":1}'
jq -e '.items[0].citation=="effort-matters" and (.items[0]|has("id")|not)' "$tmp/response" >/dev/null
if [[ ${1:-tcp} == unix ]]; then
  printf '%s\n' "$reader" >"$tmp/reader.token"
  WALLCHECK_TOKEN_FILE="$tmp/reader.token" ./wallcheck "${endpoint[@]}" mcp >"$tmp/response" <<'MCP'
{"jsonrpc":"2.0","method":"initialize","id":1,"params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"fixture","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","method":"tools/call","id":2,"params":{"name":"wallcheck_evidence","arguments":{"question":"Break down effort by matter","limit":1}}}
{"jsonrpc":"2.0","method":"tools/call","id":3,"params":{"name":"wallcheck_preview","arguments":{"question":"Which five matters took the most time?"}}}
MCP
  jq -es 'length==3 and .[1].result.structuredContent.items[0].citation=="effort-matters" and
    .[2].result.structuredContent.provenance.metric.id=="logged_minutes" and
    (.[2].result.structuredContent|has("rows")|not)' "$tmp/response" >/dev/null
  echo '200  Local MCP evidence and preview agree on the matter breakdown'
fi
request "$reader" POST analytics/plan 200 "$question"
jq -e 'has("rows") == false and .provenance.guidance.example=="effort-total"' "$tmp/response" >/dev/null
request "$reader" POST analytics/query 200 "$question"
jq -e '.rows==[{"value":30}] and .provenance.route=="example"' "$tmp/response" >/dev/null
echo '200  Reviewed example and preview agree on the selected metric'
printf '%s\n' "$reader" | ./wallcheck "${endpoint[@]}" -verified ask 'Total minutes by matter from 2026-06-01 to 2026-06-30?' >"$tmp/response"
jq -e '.rows == [{"group":"A","value":30}]' "$tmp/response" >/dev/null
request "$owner" POST analytics/reports 200 "$(jq -c '{team:"deal",sql:.sql}' "$tmp/response")"
report=$(jq -er .id "$tmp/response")
request "$reader" GET "analytics/reports/$report" 200
jq -e '.rows == [{"group":"A","value":30}]' "$tmp/response" >/dev/null
echo '200  The CLI and shared report show 30 minutes'
request "$owner" DELETE "resources/$chat/sources/$file" 200
request "$admin" PUT matters/B/wall 200 '{"mode":"exclude","emails":["reader@firm.example"],"expected_version":1}'
request "$reader" GET "resources/$chat" 404
echo '404  The detached source still protects the answer'
stop_server
start_server "${1:-tcp}"
request "$reader" GET "resources/$chat" 404
jq -e '.=={"error":"not found"}' "$tmp/response" >/dev/null
request "$owner" GET "resources/$chat" 200
echo '404  Denial survived restart, owner still has access'
request "$reader" POST analytics/query 409 "$verified"
request "$reader" POST analytics/query 200 "$question"
jq -e '.rows==[{"value":0}]' "$tmp/response" >/dev/null
request "$reader" GET "analytics/reports/$report" 200
jq -e '.rows == []' "$tmp/response" >/dev/null
request "$owner" GET "analytics/reports/$report" 200
jq -e '.rows == [{"group":"A","value":30}]' "$tmp/response" >/dev/null
echo '200  Same report after restart, reader sees no rows and owner still sees 30 minutes'
request "$admin" DELETE analytics/grants/worklog/reader 200
request "$reader" GET "analytics/reports/$report" 403
echo '403  Revoked dataset grant blocks the report'
run_cli disable owner
request "$owner" GET "resources/$chat" 401
echo '401  Disabled token rejected by the running server'
