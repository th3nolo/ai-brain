# Company Brain

Company Brain helps employees find company decisions, runbooks, documents, support tickets and conversations, then turn recurring questions into answers their team can verify. Each result points to a source revision, passage and steward. The system can show conflicting answers and say when the available evidence is insufficient.

[Interactive walkthrough](https://th3nolo.github.io/ethical-walls-poc/) · [Try the research workflow](BRAIN.md#try-it-with-a-clean-workspace) · [Research API and agent tools](BRAIN.md#research-contract) · [Product priorities and 29 references](RESEARCH.md) · [Operations](deploy/README.md) · [Security review](SECURITY.md)

## What an employee sees

**Who approves Atlas rollbacks?** The first search returns the incident runbook and the excerpt naming the incident commander. A teammate proposes a short answer. After the operations steward checks the source, the next person receives the reviewed answer with its citation. When the runbook changes, the old answer disappears from research.

| Job | How it works |
| --- | --- |
| Research a decision | Search across sources the caller can read. Narrow results by team space or record type. Open the exact revision and passage behind a result while it remains current. |
| Preserve team knowledge | Propose a source-backed answer. A separate steward approves or retires it. Expiry, withdrawal and team revocation take effect on subsequent reads. |
| Work with an assistant | Call `company_research` from a trusted MCP host. The optional local model can select passages and abstain. The client checks source visibility again after inference. |
| Verify a number | Use [governed analytics](ANALYTICS.md) to preview and run a reviewed calculation with a defined grain and source. |
| Investigate a code change | Use the separate [engineering tools](ENGINEERING.md) for repository structure, executable behavioral contracts and historical replay. |

## One Linux package

Company Brain 0.13.0 runs as one Go program with a private SQLite database per organization. Source connectors push updates over HTTP. Search and review work offline. The existing `wallcheck` executable name, service unit and data paths are retained for upgrades. The two executable names refer to the same program. **Back up before migrating to schema v12.** Existing data is never copied into the company index automatically.

Build with a patched Go toolchain, GCC, Make, Bash, binutils, GNU tar, gzip, curl and jq on Linux.

```sh
make package
(cd dist && sha256sum -c *.tar.gz.sha256)
```

The package build rehearses installation and a complete source-to-answer workflow. [Run the quickstart](BRAIN.md) from the checkout or unpacked release. See the [installation guide](deploy/README.md#installation) for persistent state.

## Product direction

[Notion](https://www.notion.com/a-new-shape-for-work) and [Stripe](https://stripe.dev/blog/meet-stripes-knowledge-ai-platform) inform the shared workspace and departmental ownership model. [Alaan](https://engineering.alaan.com/blog/how-we-built-alaans-brain) informs transparent retrieval. [Meta](https://engineering.fb.com/2026/09/02/ml-applications/organizational-second-brain-ai-learns-from-experts/) informs reviewed corrections. [Ramp](https://engineering.ramp.com/post/meet-ramp-research), [Shopify](https://shopify.engineering/under-the-river) and [Cloudflare](https://blog.cloudflare.com/internal-ai-engineering-stack/) inform how people and agents reach the same knowledge through different tools. The [design review](RESEARCH.md) ties all 29 sources to implementation choices and follow-up work.

This release targets a single-host pilot. Built-in retrieval is lexical, with optional local model selection. Managed connectors, conversation history, enterprise SSO and distributed search are still future work. Review team boundaries and the [deployment checklist](SECURITY.md#before-accepting-real-records) before ingesting confidential content.

## Specialist tools

[Analytics and questions](ANALYTICS.md) · [Metric definitions and guidance](CONTEXT.md) · [Plan retrieval and MCP](KNOWLEDGE.md) · [Source maps and executable contracts](ENGINEERING.md) · [HTTP reference](API.md)

## Which files might a change affect?

The CI package includes an offline [infra-lens](https://github.com/th3nolo/infra-lens) map in `engineering/wallcheck-studio.html` and a paired replay in `engineering/replay.json`. Select an HTTP handler to inspect references to other service files. These tools work from committed source and run separately from customer requests. The developer tools do not open the database. Upgrading the service from 0.5.0 or 0.6.0 migrates schema v5 to v11.

For test expectations, HTTP response contracts and guard conditions, run `./wallcheck -behavior map` from a full checkout. The [behavioral evidence guide](ENGINEERING.md#look-up-behavioral-evidence) covers local search and the optional infra-lens connector. The graph links fixture-specific invariants and counterexamples to named tests. Developers can replay a selected test offline with `knowledge.py check` on Linux.

From a full checkout, run `./wallcheck map` for the source graph or `./wallcheck replay` to repeat the comparison. The first four merges yielded seven correct file picks out of twelve with references and two with names alone. Uniform selection would average about six. This small test measures file selection only. See the [method, limitations and combined build](ENGINEERING.md) to reproduce the experiment or try a local model.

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

For the optional restricted-resource and analytics walkthrough, create a restricted workspace and store a file. For team knowledge, start with the [Company Brain example](BRAIN.md).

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

- `make evals` produces `dist/company-scorecard.json` with separate retrieval, abstention, permission and workflow checks. The [fictional questions](test/company.json) name the intended source and passage. The [walkthrough test](brain_walkthrough_test.go) verifies every example against the API. The packaged scorecard contains test IDs and outcomes only.
- The optional model path uses a test transport for the credential boundary, malformed selections and access changes during inference. It needs separate quality checks with the deployed model.


- `make security` runs govulncheck on source and binary. See [security review](SECURITY.md) for setup and scope.
- `make test` checks formatting and module integrity, runs Go vet, and executes the [integration tests](service_test.go) under the race detector. Tests include concurrent policy writes, rollback on audit failure, and access after restarting.
- The [SQL policy test](policy_test.go) checks 1,152 combinations of two walls, direct and team grants, team membership, admin status, and source removal.
- `make simulator` runs the optional Node.js tests for the [restricted-resource simulator](docs/restricted.html). GitHub Pages uses fictional data and its own JavaScript implementation. The Go service never trusts browser decisions or serves fixture data.
- A [systemd unit](deploy/wallcheck.service) and [operations guide](deploy/README.md) cover local installation, credential rotation, backup, and restore.

**Deployment boundary.** This is a single-organization, single-host reference service. It serializes authorization transactions and uses local opaque bearer tokens. It accepts policy pushes and returns text for a caller’s model. It does not poll a provider, infer undeclared sources, host a model, or provide SSO, encrypted storage, distributed replication, or tamper-proof logs. Review the [trust assumptions](deploy/README.md#trust-boundaries) before using confidential information.
