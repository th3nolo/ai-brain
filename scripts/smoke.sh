#!/usr/bin/env bash
# Exercise the built binary against a fresh database. Never echo or pass keys in argv.
set -euo pipefail
umask 077
tmp=$(mktemp -d)
pid=
stop_server() {
  if [[ -n "$pid" ]]; then
    kill -TERM "$pid" 2>/dev/null || true
    wait "$pid"
    pid=
  fi
}
cleanup() {
  stop_server || true
  rm -f "$tmp"/{db,db-wal,db-shm,log,response}
  rmdir "$tmp"
}
trap cleanup EXIT
run_cli() { ./wallcheck -db "$tmp/db" "$@"; }
start_server() {
  ./wallcheck -db "$tmp/db" -listen 127.0.0.1:0 serve 2>"$tmp/log" &
  pid=$!
  for attempt in {1..100}; do
    addr=$(awk '/listening on 127.0.0.1:/{print $NF}' "$tmp/log")
    if [[ -n "$addr" ]]; then
      base="http://$addr"
      if curl -q --noproxy '*' --max-time 2 -fsS "$base/healthz" >/dev/null; then return; fi
    fi
    sleep 0.05
  done
  cat "$tmp/log" >&2
  exit 1
}
request() {
  local status
  status=$(printf 'Authorization: Bearer %s\n' "$1" | curl -q --noproxy '*' --max-time 10 -sS \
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
start_server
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
request "$owner" DELETE "resources/$chat/sources/$file" 200
request "$admin" PUT matters/B/wall 200 '{"mode":"exclude","emails":["reader@firm.example"],"expected_version":1}'
request "$reader" GET "resources/$chat" 404
echo '404  The detached source still protects the answer'
stop_server
start_server
request "$reader" GET "resources/$chat" 404
jq -e '.=={"error":"not found"}' "$tmp/response" >/dev/null
request "$owner" GET "resources/$chat" 200
echo '404  Denial survived restart, owner still has access'
run_cli disable owner
request "$owner" GET "resources/$chat" 401
echo '401  Disabled token rejected by the running server'
