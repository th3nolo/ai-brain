# Analytics under ethical walls

A team can share a report without sharing the underlying documents. Wallcheck stores the query definition and reruns it as each viewer. The same report can correctly show different totals to two colleagues.

This is a single-host adaptation of [Cloudflare’s Town Lake and Skipper architecture](https://blog.cloudflare.com/our-unified-data-platform/). It uses two curated SQL datasets and the existing [resource authorization views](schema.sql). The [version 2 migration](analytics.sql) adds review records, expiring grants, work events, and report definitions. It leaves all analytics access closed at first. [Schema v3](security.sql) enforces credential lifetimes and removes incoming grants on disable. [Schema v4](dimensions.sql) adds facts, calendar dimensions, checks, feedback and report versioning. [Schema v5](context.sql) adds steward approval of example queries. [Schema v6](memory.sql) adds private question memory. [Schema v7](semantic.sql) supports paraphrases and steward decisions. [Schema v8](feedback.sql) isolates feedback on confirmed matches. [Schema v9](collective.sql) records opt-in contributions. [Schema v10](impact.sql) records paired plan assessments. [Schema v11](knowledge.sql) binds selections to grant generations and indexes active memory. Both APIs and the question client ship in the [same package](README.md#one-linux-package).

## Run it

Run `make smoke` for a disposable example. The [script](scripts/smoke.sh) creates a chat under matter A, attaches a matter B file, and records 30 minutes against the chat. The CLI and a team report both return 30. The owner detaches the file and an admin blocks the reader from B. Even after restarting, the reader sees no rows. The owner still sees 30. Removing the dataset grant returns 403.

For a persistent example, use the [restricted workspace setup](RESTRICTED.md#run-the-service) through the file share, keeping the server running. With a new database, the following grants Maya and Leo one hour to use the reviewed worklog fields.

```sh
api "$admin" GET analytics/catalog
api "$admin" PUT analytics/catalog/worklog '{"expected_version":0,"columns":["matter","kind","day","minutes"]}'
for person in maya leo; do
  api "$admin" PUT "analytics/grants/worklog/$person" '{"version":1,"ttl_seconds":3600}'
done
api "$owner" PUT "resources/$file/events/review-01" '{"day":"2026-06-01","minutes":30}'
printf '%s\n' "$reader" | ./wallcheck ask 'Total minutes by matter?'
```

Use the normalized SQL in the answer to save a report. Both people belong to the `deal` team from the setup.

```sh
report=$(api "$owner" POST analytics/reports '{"sql":"SELECT matter, SUM(minutes) FROM worklog GROUP BY matter","team":"deal"}' | jq -er .id)
api "$reader" GET "analytics/reports/$report"
api "$admin" DELETE analytics/grants/worklog/leo
api "$reader" GET "analytics/reports/$report"  # now 403
```

## Data and access model

| Dataset | Grain and lineage | Reviewable fields |
| --- | --- | --- |
| `inventory` | One row per resource readable by the caller | `kind`, `matter`, `owner_email` |
| `worklog` | One work event joined to its resource and checked against current readability | Same fields plus `day`, `month`, `quarter`, `year` and `minutes` |

These datasets join existing records with incoming facts in SQLite. No document body, title, user credential, or audit payload is in the analytical schema. The primary matter is the grouping key. All historical matters still participate in access checks.

1. A reviewer chooses columns. Every new review replaces the set, increments its version and removes outstanding grants. An empty set closes the dataset.
2. An administrator issues a time-limited grant for that reviewed version. Administrators also need a grant and ordinary resource access to query.
3. The compiler checks all referenced columns, including filters. An approved dataset permits row counts. Unapproved fields are hidden from ordinary catalog searches.
4. The SQL join against `readable` runs under the viewer’s identity. Only authorized rows contribute to totals, ordering, or truncation. No result cache exists.
5. Owner email is explicitly classified as sensitive. A masked query groups all addresses into one `[redacted]` bucket **before** counting. Raw email requires column approval, a `pii:true` grant, and `include_pii:true` in that direct request. Saved reports and the CLI never request raw values.

## Canonical metrics

Wallcheck follows [Anthropic’s guidance on self-service analytics](https://claude.com/es/resources/articles/how-anthropic-enables-self-service-data-analytics-with-claude) and uses a [dimensional model](https://en.wikipedia.org/wiki/Dimensional_modeling). Each measure in [metrics.go](metrics.go) has a stable ID, definition, unit and version. The dataset reviewer is its steward. The catalog exposes executable metrics to callers with a current grant and the required approvals.

| ID | Fact grain | Calculation | Interpretation |
| --- | --- | --- | --- |
| `resource_count` | One current resource | Count inventory rows | Multiple shares, attached sources and work entries do not multiply the count. |
| `event_count` | One event key within a resource | Count worklog rows | Replays of the same event key count once. |
| `logged_minutes` | One event key within a resource | Sum recorded minutes | Overlapping entries both contribute. This is unsuitable for inferring invoices or utilization. |

The two fact views read operational records directly. They join to the same resource dimension by resource ID. That dimension supplies the resource kind, primary matter and owner key. Calendar attributes come from one unique UTC date per work day. Months look like `2024-04`, quarters like `2024-Q2` and years like `2024`. Every level requires its own approval. Range predicates require the day column. The model uses current permissions and current resource attributes even when filtering historical work. It has no historical inventory snapshots.

Use a metric ID to avoid generating SQL. Supply exactly one of `metric`, `question` or `sql` on `POST /v1/analytics/query`. Named metrics accept optional `group_by`, `kind`, `limit` and paired inclusive `from` and `to`. The same approval, date and PII rules apply to every input path.

```json
{"metric":"logged_minutes","group_by":"quarter","kind":"file","from":"2024-01-01","to":"2024-12-31","require_verified":true}
```

Each answer includes a random `query_id` and a `provenance` object with metric definition, unit, metric version, steward, grain, lineage, semantic source, quality and the oldest applicable check timestamp. The top-level `version` is the dataset review version. The execution time `as_of` is distinct from source recency. Review the returned SQL, filters, redaction and truncation before drawing conclusions.

## Reconcile a closed period

Continue from the fresh [setup above](#run-it) immediately after ingesting the work entry, before revoking Leo’s grant. The source system independently reports one event and 30 cumulative minutes through June 30. Always inspect `matched`. A mismatch withdraws the previous check and returns HTTP 200 with `matched:false` so the withdrawal can commit.

```sh
api "$owner" PUT "resources/$file/work-check" '{"through":"2026-06-30","events":1,"minutes":30}' | jq -e '.matched'
answer=$(api "$reader" POST analytics/query '{"metric":"logged_minutes","group_by":"matter","from":"2026-06-01","to":"2026-06-30","require_verified":true}')
printf '%s\n' "$answer" | jq '{rows,provenance}'
printf '%s\n' "$reader" | ./wallcheck -verified ask 'Total minutes by matter from 2026-06-01 to 2026-06-30?'
```

Only a currently cleared resource owner can reconcile it. The through date must precede today in UTC. Totals cover all work on that resource from inception through the cutoff, including a zero count and zero minutes when appropriate. Late events for a checked date invalidate the check. An idempotent retry or a later work date leaves it intact.

| Quality | Meaning |
| --- | --- |
| `live` | The current inventory is read in the authorization transaction. |
| `reconciled` | Every currently readable resource matching the kind filter has a matching check covering the end date made in the past 24 hours. |
| `unbounded` | No closed period was specified for the worklog. |
| `empty_scope` | No resources in scope are readable. |
| `incomplete` | At least one visible resource lacks a covering check. |
| `stale` | All checks cover the end date but at least one is expired or dated in the future. |

Exploratory queries return quality alongside rows. Set `require_verified:true` on a query or saved report to return 409 without results unless the status is live or reconciled. A strict worklog report needs a bounded period. Set the flag again when creating the report, since the SQL string contains no quality controls. A saved report pins its metric version and recalculates quality for each viewer. A version conflict requires an owner to review and recreate the report.

## Local embedding search

Use `-embed` to find a nearby interpretation when a question falls outside the grammar. The API service keeps its network isolation. Run Ollama on the CLI host, disable cloud inference with `OLLAMA_NO_CLOUD=1` in the Ollama server environment and install a trusted local model with `ollama pull all-minilm`. Wallcheck contacts only the loopback endpoint. The operator controls whether that process logs or forwards inputs. Keep confidential details out of questions.

With the holdings examples approved and a reader grant, try the following.

```sh
q='Give me a tally of the files at my disposal'
preview=$(printf '%s\n' "$reader" | ./wallcheck -embed all-minilm ask "$q")
printf '%s\n' "$preview" | jq .
```

A deterministic answer returns rows directly. A vector suggestion has `confirmation_required`, SQL, source, similarity and a match ID. Check the measure, grouping, dates, filters and limit. For the example above, expect an inventory count restricted to files. Only after checking the SQL, use the same wording and identity to confirm.

```sh
id=$(printf '%s\n' "$preview" | jq -er 'select(.confirmation_required) | .match')
printf '%s\n' "$reader" | ./wallcheck -match "$id" ask "$q"
```

Add `-verified` on the confirmation command to require verified results. Include `-socket /run/wallcheck/api.sock` on both commands for the packaged service. The model is optional and installed separately. To exercise the live integration test, run `WALLCHECK_TEST_ENCODER=all-minilm go test -run TestLocalEncoder -v`.

### Retrieval and access checks

* The CLI sends the question to `POST /v1/analytics/matches`. Existing deterministic matches win. Ambiguous requests still require clarification. A recognized domain restricts the search. With no trigger, the server searches only active reviewed domains with a current reader grant.
* The API returns up to 32 distinct eligible plans per domain, drawn from the caller's personal memory, approved organization plans and reviewed examples in that order for duplicate statements. Supported grouping and kind constraints apply before ranking and truncation. [Knowledge retrieval](KNOWLEDGE.md) exposes the reviewed evidence separately. Explicit ISO date bounds must match. Each label describes a constrained calculation. No private source wording, resource content, result rows, tokens or SQL go to the encoder. The current question and generated labels do. Vectors live only during ranking.
* The CLI ranks by cosine similarity. A score below 0.55 or a lead below 0.05 yields no suggestion. These are initial heuristics for local testing. Scores vary by encoder and do not measure correctness. A similar plan may miss exclusions, relative dates or business nuances. No model-generated SQL runs through this path.
* Submit `question` and `match` to `POST /v1/analytics/query` or `/v1/analytics/plan`. The selection is bound to the authenticated user, exact wording, current grant generation, source, plan and review. The server rebuilds the candidate set, checks the selected plan and applies current ethical walls on execution. A revoked or replaced source invalidates the selection. After a successful confirmation, repeat the question without the match ID. The ID grants no access on its own.

### Learning from confirmations

Only a successful execution with a confirmed match creates a private entry. Previews, refusals and failed executions leave memory unchanged. The first answer has route `embedding`. Ask again without `-match` to use route `memory`, even for phrases with no recognized domain keyword. The server rechecks the grant, reviewed fields and ethical walls and computes fresh results.

To correct an answer, use the [feedback example](#personal-query-memory) with the query ID of the confirmation or a replay. A validated replacement changes only this question for this user. Its description becomes a candidate for other questions. New embedding suggestions still require confirmation. The encoder weights and similarity thresholds stay fixed.

Sending only a reason dismisses the confirmed mapping and suppresses the same SQL for that normalized question, even if another example offers it. The dismissal counts toward the 256-entry limit and expires with the mapping or when another interpretation replaces it. It has no effect on the original source question, other people or the organization review.

A shared plan retains its approval dependency through private confirmations and corrections. Withdrawal removes these dependent entries. Personal feedback never publishes guidance. Pre-v8 confirmations lack a separate question key, so they accept categorical reports but cannot receive a new replacement. Confirm again on v8 to teach the question.

## Semantic memory and organization sharing

Wallcheck uses a local English grammar for resource counts, work entry counts and logged minutes. For example, “How many files are available?” and “Show the number of documents” have the same intent. “Show yearly effort” and “Give me logged minutes per year” also match. The metric, resource kind, grouping, dates and limit must agree. An unknown qualifier like “except archived files” prevents semantic reuse. The optional planner can still receive unfamiliar questions, so check its proposed SQL.

The grammar supplies a lookup key. A previous plan must match the entire interpretation before another phrasing can reuse it. A mistaken plan can still match the original wording. Correct it using the feedback endpoint below. Pre-v7 personal entries still support exact lookup and can be nominated using their original wording. Their fingerprints alone cannot teach paraphrases.

Built-in questions and approved examples take priority. Next come exact personal memory (`memory`), personal paraphrases (`semantic`) and approved organization plans (`shared`). All three skip model generation. A shared answer includes `provenance.guidance.learning`, the decision ID. Results are computed for the current reader. Organization scope means one Wallcheck database, with each reader still subject to their own permissions.

### Share a corrected interpretation

Start with a personal plan that counts files, learned through a successful proposal or correction. Nominate it explicitly. Only the controlled SQL interpretation enters the review list. The audit records the actor and decision. The SQL may contain date ranges, so check them before submitting.

```sh
candidate=$(api "$reader" POST analytics/learnings '{"question":"How many files are available?"}')
id=$(printf '%s\n' "$candidate" | jq -er .id)
api "$admin" GET analytics/domains/holdings/learnings
```

The current dataset steward must review the measure, filters, grouping and limit. For this example, check for a resource count filtered to files. After review, approve the immutable candidate ID or use `reject` to discard it.

```sh
api "$admin" PUT "analytics/domains/holdings/learnings/$id" '{"decision":"approve"}'
api "$another_reader" POST analytics/query '{"question":"Show the number of documents"}'
```

To stop reuse, submit `{"decision":"withdraw"}` to the same PUT route. Rejected and withdrawn IDs cannot be approved again. Each domain supports 256 pending and approved entries combined. Review expiry blocks access, and updating the domain review removes its candidates and approvals. A shared plan has its own lifecycle. Forgetting a personal mapping leaves the steward's decision intact. Readers can flag shared answers with categorical feedback. Only the steward can withdraw a shared plan.

### Collective proposals from recurring corrections

Corrections are private by default. Add `contribute: true` when submitting a replacement to let it count toward a steward proposal. For example, if the confirmed answer counted all resources but the question called for files, submit the narrower plan.

```sh
id=$(printf '%s\n' "$answer" | jq -er .query_id)
api "$reader" PUT "analytics/feedback/$id" \
  '{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = '\''file'\''","contribute":true}'
```

The caller must own the query and have a current, correctable private mapping. Contributions must change the plan within the same reviewed domain and measure. Wallcheck rejects contributions containing a date range or an owner email grouping in either calculation. Leave out `contribute` for private feedback. Repeating a submission requires the same consent choice. Older private corrections stay private after upgrade.

The review queue automatically proposes a change when **three distinct enabled accounts** with current dataset grants have made the same correction in the last 30 days. Wallcheck compares canonical original SQL, corrected SQL and reason under the current domain revision and review version. Different questions can lead to the same change. Stewards should check whether both calculations are valid for different questions.

```sh
api "$admin" GET analytics/domains/holdings/learnings |
  jq '.[] | select(.collective and .state == "pending")'
```

The steward sees `previous_sql`, `sql`, `reason` and the proposal ID. The list omits contributor identities, prompts, result rows and exact counts. Existing administrator audit permissions still apply. The threshold limits disclosure but cannot guarantee anonymity in small teams. The queue favors the most common changes and shows at most one proposal per replacement, within the existing 256-item limit.

Use the same decision endpoint shown above. The server recomputes eligibility at decision time. A proposal that lost support returns 404. A dismissed, superseded, expired or evicted correction stops counting. Rejection or withdrawal retires the same change for this review. Approval makes the corrected plan available for matching. It leaves the original calculation intact and grants no data access. Approved plans follow the normal steward withdrawal and domain review lifecycle.

### Measuring collective learning accuracy

Use this when an answer's `provenance.guidance.learning` starts with `collective-`. The original reader can voluntarily assess the calculation within 28 days of execution. Check the SQL against the question, including filters, grouping, dates and limits. If it is right, confirm it.

```sh
qid=$(printf '%s\n' "$answer" | jq -er .query_id)
api "$reader" PUT "analytics/evaluations/$qid" '{"correct":true}'
```

If the calculation is wrong, send the expected SQL **instead**. For example, a reader who wanted the count of all accessible resources could submit the following.

```sh
api "$reader" PUT "analytics/evaluations/$qid" \
  '{"expected_sql":"SELECT COUNT(*) FROM inventory"}'
```

Wallcheck parses the reference using the active domain and approved fields. It never runs the reference or stores its text. It records which canonical plan matches the reference, either the approved plan, the previous plan that prompted the correction, or neither. A simple negative vote cannot distinguish the last two cases. Equivalent verdicts are idempotent and a conflicting verdict returns 409. Evaluations and personal corrections are separate. Submit [feedback](#personal-query-memory) to change your own mapping.

The reader needs a current grant. Only successful executions of the approved SQL qualify, including unchanged replays. A private edit that diverges from the approved SQL cannot affect that learning's score. Previews, model similarity scores, ordinary feedback, manual nominations and unrated queries do not count. Withdrawal or a new domain review removes the evaluations with the approval. The audit event retains the actor and learning ID without the verdict.

#### Steward review

The active dataset steward can inspect the report and look up the corresponding approved SQL by ID.

```sh
api "$admin" GET analytics/domains/holdings/impact | jq .
api "$admin" GET analytics/domains/holdings/learnings | jq .
```

Each window counts the latest evaluated query per enabled reader with a current grant, using the execution date. Windows with fewer than three distinct readers omit the scores. The report contains no names, question text, result values, exact sample sizes or individual verdicts. This reduces disclosure but cannot guarantee anonymity in small groups.

* `recent_14d` and `prior_14d` cover two consecutive 14-day periods. `approved_pct` and `previous_pct` measure exact agreement against the same reader references. A reference matching neither counts as a miss for both. `lift_pp` is the approved percentage minus the previous percentage.
* `change_pp` measures the change in approved accuracy between windows. With both windows available, a drop of at least 20 percentage points sets `regression` to true. Thresholds use unrounded scores.
* These are opt-in judgments about the intended calculation. They cannot establish source-data correctness, the answer an alternative router would have chosen, or causal improvement. Volunteer bias and changes in the reader mix can affect the trend.

| Recommendation | Rule, in priority order |
| --- | --- |
| `collect_more` | The recent window lacks three eligible readers. |
| `withdraw` | At least three recent readers reported misses. In addition, the approved plan scored at most 50% or lost to the previous plan. |
| `review` | A regression, nonpositive lift or accuracy at or below 50% warrants investigation. |
| `keep` | Recent approved accuracy exceeds 50% with positive lift and no detected regression. |

Recommendations are advisory. Reproduce suspected errors with authorized examples, check data quality and review the business definition before using the existing steward withdrawal endpoint. The report never changes a reader's access or publishes a replacement.

## Personal query memory

A confirmed embedding match or successful planner proposal teaches Wallcheck how to answer the same question for that account. Repeat the question with the CLI or send just the question to the query endpoint. The context endpoint signals a hit with `"memory":true`. The CLI skips Ollama and the answer shows `provenance.route` as `memory`. Each execution gets a fresh query ID and recomputes results under current grants, walls and quality settings. Send `require_verified` on each strict request.

For exact matches, only case, whitespace and trailing question marks, periods and exclamation marks are normalized. Built-in questions and reviewed examples take priority. Previews, denied requests, reports and direct SQL never teach a mapping. Old audit entries lack question keys and cannot be imported. A successful plan can still misunderstand the question. Check the returned SQL, especially for relative dates because literal date ranges stay fixed.

For example, if a planner counted all resources for a question about files, use the original or repeated answer's query ID to replace that interpretation.

```sh
id=$(printf '%s\n' "$answer" | jq -er .query_id)
api "$reader" PUT "analytics/feedback/$id" \
  '{"reason":"filter","corrected_sql":"SELECT COUNT(*) FROM inventory WHERE kind = '\''file'\''"}'
```

Send a reason alone to forget a planner proposal or [dismiss a confirmed match](#learning-from-confirmations). A replacement must use the same active domain, measure and permitted fields. For a different measure, forget and rephrase. A replacement for an obsolete or missing mapping returns 409. Feedback on an older interpretation cannot undo a newer fix. Repeating identical feedback is safe.

Each account retains up to 256 mappings. They stop matching after 30 days from creation or correction, a new review or a revision change. Expired entries are pruned on the next proposal or confirmation for that account. Disabling the account removes its mappings. Memory stores a keyed question fingerprint and canonical SQL, never prompt text or rows. Protect the database and backups because they contain the key and someone with both can test guesses. The audit and feedback history, including corrected SQL, survives forgetting.

## Corrections and evaluation

A caller can record a single categorical correction on their own query. Valid reasons are `metric`, `filter`, `freshness` and `other`. The same correction is idempotent. A conflicting correction returns 409. Corrections have no effect on business definitions or access.

```sh
id=$(printf '%s\n' "$answer" | jq -er .query_id)
api "$reader" PUT "analytics/feedback/$id" '{"reason":"filter"}'
api "$admin" GET analytics/quality
```

The admin endpoint aggregates successful v4 queries and correction counts over 30 days by measure, input path and quality. The proposal and memory routes distinguish initial plans from reuse. The counts measure reported corrections, with no inference about unreported errors. Review them with the [evaluation suite](metrics_test.go). Run `make evals` for a fixed dataset with hidden rows, duplicate shares, an idempotent retry and a quarter boundary. All 24 questions and their SQL replays must pass. CI publishes the per-case JSON stream under the tested commit.

## HTTP API

The [main API conventions](API.md) apply. Each write body is a flat JSON object.

| Route | Semantics |
| --- | --- |
| `GET /v1/analytics/catalog?q=term` | Search dataset names, descriptions and discoverable fields. Returns lineage, approval version, caller grant expiration in Unix seconds (0 if inactive), and PII capability. Administrators see pending fields. |
| `PUT /v1/analytics/catalog/{dataset}` | Admin replaces the allowlist using `{"expected_version":0,"columns":["matter","kind"]}`. A stale review returns 409. |
| `PUT /v1/analytics/grants/{dataset}/{person}` | Admin sets `{"version":1,"ttl_seconds":3600,"pii":false}`. Duration is 1 to 86,400 seconds. A missing review or stale version returns 409. |
| `DELETE /v1/analytics/grants/{dataset}/{person}` | Revoke the grant immediately. |
| `PUT /v1/resources/{id}/events/{event}` | A cleared resource owner sends `{"day":"2026-06-01","minutes":30}`. Use a stable, non-sensitive event ID per resource, a UTC date, and 1 to 1,440 whole minutes. Same-key retries with the same data are idempotent. Different data returns 409. |
| `POST /v1/analytics/query` | Supply a metric or up to 512 bytes of `sql` or `question`. Optionally request raw email with `include_pii`. Missing clearance to a dataset or column returns 403. Hidden resources contribute zero rows. |
| `POST /v1/analytics/reports` | A team member saves `{"team":"deal","sql":"SELECT COUNT(*) FROM inventory"}` and receives an ID. The validated definition, metric version and optional `require_verified` flag are stored. |
| `GET /v1/analytics/reports/{id}` | Owner or current team member reruns the definition under their own credentials. Other users get 404. |
| `DELETE /v1/analytics/reports/{id}` | The report owner removes the definition. |

The query response includes normalized `sql`, review `version`, execution time `as_of` in Unix seconds, `redacted`, `truncated`, and `rows` containing `value` and an optional `group`. Ungrouped empty results are zero. Grouped empty results are an empty array.

The admin audit stream records successful reviews, grant changes, ingestion, report changes and queries. Query events identify the actor, normalized plan, version, origin and raw-email flag. Authenticated analytics handler rejections record the route template and status. Query results, rejected SQL and question text are excluded. A failed audit write prevents delivery of a result.

See [analyst guidance](CONTEXT.md#api-additions) for preview, scoped planning, review and outcome monitoring. Every aggregation has a 50,000-row input limit after permissions and filters. Narrow larger queries by period or resource kind.

## Query language

The [parser and compiler](analytics.go) accept a bounded subset of SELECT. SQLite receives server-defined expressions with bound values. The client cannot submit a database statement for direct execution.

```sql
SELECT COUNT(*) FROM inventory WHERE kind = 'file'
SELECT matter, SUM(minutes) FROM worklog GROUP BY matter LIMIT 10
SELECT day, SUM(minutes) FROM worklog WHERE kind = 'chat' AND day BETWEEN '2026-06-01' AND '2026-06-30' GROUP BY day
```

Choose `COUNT(*)` or `SUM(minutes)`. Group by at most one dimension. Repeat that field in SELECT and GROUP BY. Optionally filter by kind (file, chat or project), then by an inclusive date range on worklog. With no kind filter use `WHERE day BETWEEN ...`. Groups sort by metric descending and dimension ascending. The default and maximum limit is 100. Unsupported SQL returns 400.

## Ask in plain English

Without a model, `ask` sends a question to a deterministic parser. Start with “how many”, “count”, or “total”, then use “files”, “projects”, “chats”, “resources”, “events”, or “minutes”. Optionally append “by matter”, “by kind”, “by day”, “by month”, “by quarter”, “by year”, or “by owner email”. Worklog questions also accept “from YYYY-MM-DD to YYYY-MM-DD”. Unknown phrasing returns 422.

The CLI uses the deterministic grammar first, even with a model selected. It requests clarification for recognized ambiguous terms such as billable time or active users. The optional planner receives the embedded [analysis runbook](guidance/runbook.md) and a [single approved domain](CONTEXT.md) with its filtered schema and examples. The [metric reference](guidance/knowledge.md) remains available to operators. First approve the applicable domain using the [review walkthrough](CONTEXT.md#try-it-with-the-bundled-binary). For broader wording, [the CLI](ask.go) can use an installed local model supporting [Ollama structured outputs](https://docs.ollama.com/capabilities/structured-outputs). Set `MODEL` to its local name. No model is installed or contacted by default.

```sh
printf '%s\n' "$reader" | ./wallcheck -model "$MODEL" ask 'Rank the top three matters by recorded minutes'
```

For a new phrasing, the CLI fetches a reviewed domain bundle and sends only the question, instructions, examples and approved schema to `127.0.0.1:11434/api/chat`, and accepts a proposed SQL string. One formatting repair is allowed. Wallcheck revalidates the plan, identity, grant and current walls at execution. The model receives neither the bearer token nor result rows. Check the returned SQL for intent. Model output can be valid and still answer the wrong question.

Use a trusted, local-only model runtime and keep sensitive information out of command arguments and prompts. The CLI process makes the model call outside the database transaction. The HTTP server makes no outbound model calls.

## Scope

This implementation covers a local catalog, idempotent event ingestion, SQL aggregates, an optional model planner and live team reports. There is no distributed warehouse, automatic PII scanner, unrestricted SQL, scheduled transformation engine or chart renderer. The allowlist and sensitivity annotations are maintained in [catalog.go](catalog.go). Review changes to the meaning of a field before deploying them. Raw-event accuracy depends on the submitting owner. Aggregation does not anonymize small groups.
