# Wallcheck

A Linux service for enforcing legal matter restrictions on files, projects, conversations, retrieval, and shared analytics. It runs as a single Go binary with an embedded SQLite schema. The server starts empty and uses its own identities, grants, and policy records.

[Install the Linux package](#one-linux-package) · [Security review](SECURITY.md) · [Run the service](#run-the-service) · [HTTP API](API.md) · [Analytics and questions](ANALYTICS.md) · [Analyst guidance](CONTEXT.md) · [Knowledge tools and MCP](KNOWLEDGE.md) · [Engineering map and replay](ENGINEERING.md) · [Linux operations](deploy/README.md) · [Optional browser simulator](https://th3nolo.github.io/ethical-walls-poc/)

## One Linux package

Wallcheck 0.12.0 ships the ethical wall service, governed analytics and question CLI together. Both APIs use the same account, transaction, audit log and SQLite database. The package includes a systemd unit, service account definition, installer, documentation and build metadata. Production mode uses a Unix socket. The browser simulator remains a separate learning aid.

[Governed retrieval](KNOWLEDGE.md) returns cited plans under the reader’s current grants. The same binary includes an optional local MCP adapter for evidence and plan previews. Readers can forget private mappings. See the [design references](KNOWLEDGE.md#design-references) for the engineering articles behind the implementation.

[Local embedding search](ANALYTICS.md#local-embedding-search) suggests an authorized query for unfamiliar phrasing. Review the SQL before confirming a match. [Confirmed matches and corrections](ANALYTICS.md#learning-from-confirmations) teach private memory and leave shared guidance under steward control.

[Collective learning](ANALYTICS.md#collective-proposals-from-recurring-corrections) proposes matching corrections from three or more consenting users for steward review. [Impact reports](ANALYTICS.md#measuring-collective-learning-accuracy) compare approved and previous calculations against reader assessments and flag regressions.

[Semantic memory](ANALYTICS.md#semantic-memory-and-organization-sharing) recognizes supported paraphrases and lets stewards approve nominated plans for the organization. Back up before upgrading to schema v11.

Build on Linux with a current patched Go toolchain, GCC, Make, Bash, binutils, GNU tar, gzip, curl and jq. From a checkout, run the following commands.

```sh
make package
(cd dist && sha256sum -c *.tar.gz.sha256)
```

The build verifies a clean staged installation by running the end-to-end scenario from the extracted package. Follow the [installation guide](deploy/README.md#installation) and [deployment checklist](SECURITY.md#before-accepting-real-records). **Existing systems must back up before upgrade. Tokens issued before schema v3 expire 24 hours after their first migration through v3.**

## Which files might a change affect?

The CI package includes an offline [infra-lens](https://github.com/th3nolo/infra-lens) map in `engineering/wallcheck-studio.html` and a paired replay in `engineering/replay.json`. Select an HTTP handler to inspect references to other service files. These tools work from committed source and run separately from customer requests. The developer tools do not open the database. Upgrading the service from 0.5.0 or 0.6.0 migrates schema v5 to v11.

For test expectations, HTTP response contracts and guard conditions, run `./wallcheck -behavior map` from a full checkout. The [behavioral evidence guide](ENGINEERING.md#look-up-behavioral-evidence) covers local search and the optional infra-lens connector.

From a full checkout, run `./wallcheck map` for the source graph or `./wallcheck replay` to repeat the comparison. The first four merges yielded seven correct file picks out of twelve with references and two with names alone. Uniform selection would average about six. This small test measures file selection only. See the [method, limitations and combined build](ENGINEERING.md) to reproduce the experiment or try a local model.

## Inspiration

- Harvey’s [*Building Ethical Wall Enforcement Into Harvey*](https://www.harvey.ai/blog/building-ethical-wall-enforcement-into-harvey) by Shuaiwei Cui, Lilly Xia, and Nick Howlett (November 13, 2026) inspired the matter controls and persistent source history.
- Cloudflare’s [*How we built Cloudflare’s data platform and an AI agent on top of it*](https://blog.cloudflare.com/our-unified-data-platform/) by Brian Brunner, Dmitry Alexeenko, and Matt Moen (May 28, 2026) inspired the governed catalog, query service and question interface.
- Anthropic’s [self-service analytics practices](https://claude.com/es/resources/articles/how-anthropic-enables-self-service-data-analytics-with-claude) by Josh Cherry, Clement Peng, Johanne Jiao, Justin Leder and Chen Chang inspired the metric registry, paired guidance, provenance, correction feedback and evaluation suite.
- [Dimensional modeling](https://en.wikipedia.org/wiki/Dimensional_modeling) informed the separate inventory and worklog facts, shared resource dimension and UTC calendar.
- Navo Das at incident.io described [building an agentic data analyst](https://incident.io/blog/agentic-data-analyst-pt-i) and [evaluating agentic data systems](https://incident.io/blog/evals-for-agentic-data-systems). Those articles informed the query preview, domain routing, audit trace and three kinds of evaluation.
- The nao [analytics evaluation guide](https://getnao.io/blog/analytics-agent-benchmark-context-stack/) and [context benchmark](https://getnao.io/blog/context-impact-analytics-agent/) inspired independent SQL comparisons, compact context and actionable result differences.
- Pavlina Mitsou and Jonathan Warburton’s [Spotify Engineering article about domain expertise](https://engineering.atspotify.com/2026/6/encoding-your-domain-expert-the-context-layer-behind-spotifys-data-assistant) inspired stewardship of example pairs, scoped schema descriptions and health signals.
- Sayam Bohra, Haotian Mi and Victor Huang at Grab Engineering described [replaying merged changes to evaluate a knowledge base](https://engineering.grab.com/replaying-merged-changes-knowledge-base-coding-agents-better). Their paired design inspired the historical file selection experiment.
- [Cerebras Engineering](https://www.cerebras.ai/blog/how-we-built-our-knowledge-base) inspired the offline evidence schema, contextual snippets and rank fusion used in behavioral search.
- Manuel Parra’s [infra-lens](https://github.com/th3nolo/infra-lens) provides the map format, path and impact queries, validator and offline Studio.

Wallcheck is an independent project. It has no affiliation with the companies above. No external AI subscription is required.

## The invariant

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
git clone https://github.com/th3nolo/ethical-walls-poc.git
cd ethical-walls-poc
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

Once the listener starts, create a matter, open it to the two lawyers, and store a file.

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

## Verification and scope

- `make security` runs govulncheck on source and binary. See [security review](SECURITY.md) for setup and scope.
- `make test` checks formatting and module integrity, runs Go vet, and executes the [integration tests](service_test.go) under the race detector. Tests include concurrent policy writes, rollback on audit failure, and access after restarting.
- The [SQL policy test](policy_test.go) checks 1,152 combinations of two walls, direct and team grants, team membership, admin status, and source removal.
- `make simulator` runs the optional Node.js tests for the [standalone simulator](docs/). GitHub Pages uses fictional data and its own JavaScript implementation. The Go service never trusts browser decisions or serves fixture data.
- A [systemd unit](deploy/wallcheck.service) and [operations guide](deploy/README.md) cover local installation, credential rotation, backup, and restore.

**Deployment boundary.** This is a single-firm, single-host reference service. It serializes authorization transactions and uses local opaque bearer tokens. It accepts policy pushes and returns text for a caller’s model. It does not poll a provider, infer undeclared sources, host a model, or provide SSO, encrypted storage, distributed replication, or tamper-proof logs. Review the [trust assumptions](deploy/README.md#trust-boundaries) before using confidential information.
