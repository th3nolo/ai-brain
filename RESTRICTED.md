# Restricted resources and analytics

## Optional restricted resources

The [Harvey engineering article](https://www.harvey.ai/blog/building-ethical-wall-enforcement-into-harvey) inspired the source-history safeguards in the restricted-resource subsystem. These controls apply to the separate files, projects and conversations API. Publishing content into a team knowledge space is an explicit act by a steward. Never use it to broaden a source audience.

A reader must have a resource grant **and** clearance for **every** matter attached to the work.

Consider a conversation filed under matter A that quotes a file from matter B. Removing the attachment leaves the quote in the answer. Wallcheck keeps B in the conversation’s history. If a wall later blocks a reader from B, even a previously shared link returns the same 404 as an unknown ID.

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

## Ask a question under the same walls

The [analytics service](ANALYTICS.md) combines live resource metadata with imported work events. Ask “Total minutes by matter?” or use a constrained SELECT. Each query returns the validated SQL and current results. An optional local Ollama model can translate broader questions.

A new dataset is closed until an administrator approves columns and issues a time-limited grant. Reports store a query definition. Each viewer gets fresh results filtered by their own access, including every wall inherited from removed sources.

## When can a team trust a number?

A file with two work entries is **one resource**, **two events** and the **sum of their minutes**. The [metric registry](metrics.go) defines each quantity once. The question client, named metrics, SQL and reports share those definitions. Each answer carries its units, steward, data sources, current review version and quality status.

For a closed reporting period, an owner can reconcile event counts and minute totals against source records. Strict reports require fresh checks on every readable resource in scope, including resources with zero events. Late entries invalidate coverage. A viewer’s answer and quality status both follow the ethical walls.

See the [reconciliation walkthrough](ANALYTICS.md#reconcile-a-closed-period) and the [fixed business evaluations](metrics_test.go). `make evals` runs 24 questions with known answers and their SQL replays. CI retains the results with the tested revision. This measures the supplied scenarios. It cannot predict accuracy for a different company’s terminology or data.

## Who approves an analyst’s examples?

The [guidance workflow](CONTEXT.md) separates counting resources, counting work entries and summing minutes. A dataset steward inspects the actual schema and example queries before enabling a domain. Exact matches run without a model. The optional planner sees one approved domain at a time. A query preview rechecks access and the 50,000-fact input budget without releasing results.

Guidance starts disabled on upgrade. The built-in grammar, metric API and existing reports remain available under their existing grants and the new input limit. The [analyst scorecard](CONTEXT.md#reading-the-scorecard) adds 15 cases with three trials each. CI compares results with separate SQL and tests when to ask for clarification or decline.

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
admin=$(./wallcheck add-admin policy policy@firm.example)
owner=$(./wallcheck add maya maya@firm.example)
reader=$(./wallcheck add leo leo@firm.example)
./wallcheck team deal maya leo
./wallcheck serve &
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
