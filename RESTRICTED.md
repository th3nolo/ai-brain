# AI Brain access controls for restricted records

This optional module serves teams managing files, projects and conversations with access rules that follow the material. For a policy or decision that everyone in a team can read, start with the [team guide](GUIDE.md). For a restricted document, keep its original audience and check the [record access example](https://th3nolo.github.io/ai-brain/restricted.html).

## How a record inherits restrictions

The [Harvey engineering article](https://www.harvey.ai/blog/building-ethical-wall-enforcement-into-harvey) inspired the source-history safeguards in the restricted-resource subsystem. These controls apply to the separate files, projects and conversations API. Publishing content into a team knowledge space is an explicit act by a steward. Never use it to broaden a source audience.

A reader must have a resource grant **and** clearance for **every** matter attached to the work.

Consider a conversation filed under matter A that quotes a file from matter B. Removing the attachment leaves the quote in the answer. AI Brain keeps B in the conversation’s history. If a wall later blocks a reader from B, even a previously shared link returns the same 404 as an unknown ID.

The [SQL views and trigger](schema.sql) make this rule explicit.

| Operation | Behavior |
| --- | --- |
| Import a matter | A new matter stays closed until its first policy arrives. Catalog updates leave the wall alone. |
| Change a wall | Require the observed version. Replace membership and append the audit event in one transaction. Refuse unresolved block lists. |
| Find a matter | Hide uncleared matches. Policy administrators can discover all matters, but get no automatic content access. |
| Open a project | Filter unreadable files, or require clearance for every represented matter in restricted mode. |
| Attach a project | Record every source matter, including uncited files and files added later. Detachment never subtracts history. |
| Share work | Check direct recipients immediately. Resolve team membership and recheck current clearance on every open. |
| Retrieve model inputs | Filter before ranking, then rejoin the access view before returning any text. |

## Reporting on restricted work

The [analytics module](ANALYTICS.md) can count accessible resources and work entries or sum recorded minutes. The report owner shares a definition and every viewer receives a fresh calculation under their own grants. For reporting periods, see [reconciliation](ANALYTICS.md#reconcile-a-closed-period).

## Run the service

For local development, use Linux, a patched Go toolchain with cgo enabled (tested on Go 1.27.5), a C compiler, and Make. The [SQLite driver](https://github.com/mattn/go-sqlite3) is the only Go module dependency. The smoke test uses Bash, curl and jq.

```sh
git clone https://github.com/th3nolo/ai-brain.git
cd ai-brain
make test
make smoke
```

`make smoke` builds the binary and runs [a real HTTP scenario](scripts/smoke.sh) on a temporary loopback port. It creates accounts, writes policies, shares a conversation, queries work minutes, shares a report, removes a source, changes clearance, restarts the service, and verifies revocation across both APIs. Its database is disposable.

For a persistent instance, provision local identities once. These examples keep 24-hour tokens in shell variables. Protect them as credentials.

```sh
make build
admin=$(./ai-brain add-admin policy policy@firm.example)
owner=$(./ai-brain add maya maya@firm.example)
reader=$(./ai-brain add leo leo@firm.example)
./ai-brain team deal maya leo
./ai-brain serve &
pid=$!
```

For the optional restricted-resource and analytics walkthrough, create a restricted workspace and store a file. For team knowledge, start with the [AI Brain example](BRAIN.md).

```sh
api() {
  printf 'Authorization: Bearer %s\n' "$1" |
    curl -q --noproxy '*' -fsS -H @- -H 'Content-Type: application/json' \
      -X "$2" "http://127.0.0.1:8080/v1/$3" --data-binary "${4-}"
}
api "$admin" PUT matters/A '{"client":"Northstar","name":"Acquisition"}'
api "$admin" PUT matters/A/wall '{"mode":"include","emails":["maya@firm.example","leo@firm.example"],"expected_version":0}'
file=$(api "$owner" POST resources '{"kind":"file","title":"Term sheet","matter":"A","body":"Review takes 30 days."}' | jq -er .id)
api "$owner" PUT "resources/$file/shares/user/leo"
api "$reader" GET "resources/$file"
api "$admin" GET audit
# Optional analytics setup uses these same users, token variables and file.
```

Continue with the [analytics walkthrough](ANALYTICS.md#run-it) or stop the server with `kill -TERM "$pid"`. The default database is `state/wallcheck.db`. The development command binds to numeric loopback. The packaged unit accepts only Unix socket connections. See the [API reference](API.md) for supported operations, status codes, and limits.
