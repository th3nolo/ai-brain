# AI Brain for metric stewards

A manager asks how busy a team was last month. Do they need the number of entries, total minutes or the number of files? Use this guide to review examples that help an analyst resolve that ambiguity. The responsibility here is approving a calculation. A team steward reviews [answers about company policies](GUIDE.md#turn-a-correction-into-team-knowledge) separately.

AI Brain 0.13.0 ships three domain definitions with the Linux service. An administrator reviews the dataset and its columns. That administrator becomes the steward and decides whether to approve the domain guidance. **All guidance starts pending.** Shared examples remain steward-controlled. [Recurring corrections](ANALYTICS.md#collective-proposals-from-recurring-corrections) appear in the same queue when three distinct users contribute. See [personal query memory](ANALYTICS.md#personal-query-memory) for private corrections.

| Domain | Decision | Measure | Example question |
| --- | --- | --- | --- |
| `holdings` | Count current resources | `resource_count` | How many documents can I open? |
| `activity` | Count work entries | `event_count` | Show monthly activity |
| `effort` | Sum recorded minutes | `logged_minutes` | Which five matters took the most time? |

Activity and effort deliberately share one dataset. An entry count and the duration of those entries answer different questions. An approved example can resolve a specific combination of concepts. Otherwise, competing domains prompt clarification.

## Try it with the bundled binary

Run `make package` to test the workflow against synthetic data over both supported transports. For a manual walkthrough, follow the [analytics setup](ANALYTICS.md#run-it) up to and including the first work event. Keep Leo's grant active.

First, inspect the proposed effort domain as the administrator who approved the worklog. Read the use and exclusion rules, approved fields, example SQL, revision and excluded example count. Check them against the business definition and the [runbook](guidance/runbook.md). The examples ship as candidates.

```sh
candidate=$(api "$admin" GET analytics/domains | jq -ce '.[] | select(.bundle.id == "effort")')
printf '%s\n' "$candidate" | jq
```

Once satisfied, approve exactly the inspected snapshot. The version check prevents a second reviewer from silently replacing a newer decision.

```sh
decision=$(printf '%s\n' "$candidate" | jq -c '{revision:.bundle.revision, expected_version:.bundle.review_version, approve:true}')
api "$admin" PUT analytics/domains/effort "$decision"
```

Preview and then execute with an ordinary user's credentials.

```sh
body='{"question":"How much time is recorded?"}'
api "$reader" POST analytics/plan "$body" | jq
api "$reader" POST analytics/query "$body" | jq '{rows,provenance}'
printf '%s\n' "$reader" | ./ai-brain ask 'How much time is recorded?'
```

The preview checks the current authorization, input budget and quality requirement. It returns a normalized plan, provenance and masking state. It supplies no result rows or execution token. Execution checks everything again. The example returns 30 minutes with the setup data. Its quality is unbounded because the example covers all work dates. See [closed periods](ANALYTICS.md#reconcile-a-closed-period) for strict reporting.

Withdraw guidance by reading the current domain again and submitting its current revision and review version with `approve:false`. The next request sees the change immediately. Updating a review never grants access to data.

## How routing works

1. Built-in grammar, named metrics, constrained SQL and reports still use the metric compiler. A recognized question stays deterministic, including when `-model` is present.
2. For other questions the server checks approved example wording first. Matching normalizes case, whitespace and terminal punctuation. A match runs the reviewed SQL after normal access checks. There is no fuzzy match to a nearby calculation.
3. Otherwise, whole-word triggers or a supported intent select a single domain. Missing coverage or ambiguity returns 422. A [personal or shared match](ANALYTICS.md#semantic-memory-and-organization-sharing) within the reviewed domain skips the model. Otherwise the command line can use an optional local Ollama model for a new phrasing within one approved domain. The optional [embedding search](ANALYTICS.md#local-embedding-search) can search across eligible domains when no trigger matches and requires confirmation of suggestions.
4. The CLI requests one bundle with `POST /v1/analytics/context`. The model receives the question, runbook, constrained grammar, one measure, non-sensitive approved fields and applicable examples. Its system prompt is capped at 8 KiB. No credentials, private records, frequent values, historical questions, steward ID or result samples enter the planner context. Do not include confidential data in a question.
5. A proposal must be bound to the original question, bundle revision and review version. The server routes again and checks its measure, dimensions, predicates, dataset grant and current walls. A stale review returns 409. Exact examples cannot be overridden by a proposal. The proposal label records the submitted path. It cannot prove a model understood a question.

The server limits each aggregation to **50,000 visible input facts** after applying filters. A result limit does not lower this cost. Previews, questions, SQL, named metrics and report opens all apply the same limit. Larger queries receive 422. Narrow the period or resource kind. The cap bounds aggregation input. SQLite may inspect additional records to apply authorization and filters. A five-second transaction deadline remains in force.

## API additions

All paths are relative to `/v1/analytics`. The [API conventions](API.md) and [query contract](ANALYTICS.md#canonical-metrics) apply.

| Route | Contract |
| --- | --- |
| `GET /domains` | Admin only. Candidate bundles, steward, review status, expiry in Unix seconds, approximate prompt bytes, excluded example counts and grouped query and correction signals. |
| `PUT /domains/{domain}` | Current admin steward only. Send `revision`, `expected_version` and boolean `approve`. Approval lasts 90 days. |
| `POST /context` | A user with a current grant supplies `question` for a domain outside the built-in grammar. Returns the reviewed bundle and an optional exact example ID or memory flag. |
| `POST /plan` | Accepts the same body as `/query` for preview. The input budget check reads the filtered relation and writes an audit event. |
| `POST /query` | An approved example or remembered question needs only `question`. For a new model proposal send `question`, `proposal`, `revision` and `review_version`. No raw email on either path. |
| `GET /outcomes` | Admin only. Request counts grouped by UTC day and outcome over the past 30 days. |

A dataset review changes its version and revokes outstanding dataset grants. The guidance revision binds to the filtered schema, metric and field expressions, dimensional model, examples, instructions and dataset version. Reapprove after relevant changes. Disabling a steward withdraws their approvals. An expired credential alone does not disable an identity. Guidance review governs examples and proposals. To close all access, revoke grants or change the dataset approval. Existing saved reports are independent normalized definitions subject to metric version, data grants, quality checks and ethical walls.

## Maintaining the corpus

Edit [domains.json](guidance/domains.json) under code review. Keep example data synthetic and use one primary measure per domain. Add a test for each example. CI checks trigger collisions, duplicate questions and IDs, invalid syntax, unsupported fields, mismatched measures, missing coverage and context size. A field approval can exclude individual examples. A domain with no eligible examples or no approved measure cannot activate.

Inspect `GET /domains` with `GET /outcomes` and `GET /quality`. These aggregate request activity. They do not infer correctness or unique sessions. A preview and execution are separate operations. Client-side refusals and model failures before a server request are outside the server counts. Successful queries record the domain and route, and the revision and example ID when applicable. Context reads log the IDs supplied. A user can flag their own query through the [categorical feedback API](ANALYTICS.md#corrections-and-evaluation). A correction never auto-publishes guidance.

For a recurring issue, reproduce the smallest sanitized case. Decide whether to update the guidance, route, data source, or reference expectation. Add the failing case, review the change, rerun the same fixture and obtain steward approval after deployment.

## Reading the scorecard

```sh
make evals
jq 'del(.results)' dist/analyst-scorecard.json
jq '.results[] | select(.verdict != "pass")' dist/analyst-scorecard.json
```

The 24 metric questions still run with SQL replay. The [analyst cases](test/analyst.json) add 15 scenarios, each run three times through the HTTP handler. [Independent SQL](analyst_eval_test.go) derives expected rows on the same synthetic fixture from the known viewer scope. Integer values, row count, order, domain and example are checked. Clarifications and declines require the specified 422 response and no rows, SQL or query ID.

Each trial records its timing, decision, actual and expected synthetic rows and any mismatch. A case with mixed outcomes is marked flaky. Any failed, missing or flaky case blocks packaging. The scorecard and raw test event stream are separate CI artifacts. Compare the same case IDs across revisions. These cases exercise deterministic behavior. Live model accuracy, latency on company data and user satisfaction require independent measurement.
