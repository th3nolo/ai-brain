# AI Brain for analysts and their assistants

Use this optional workflow to find a saved calculation, inspect the proposed filters and decide whether to run it. A plan describes how to calculate a number. It does not establish the current value. Access follows the reader’s dataset grants and the underlying record permissions.

| Need | Interface | What people can inspect |
| --- | --- | --- |
| Find a policy or decision | [`ai-brain research` and `brain-mcp`](BRAIN.md#local-ai-and-agent-tools) | Cited passages, approved answers and who checked them |
| Find or preview an approved calculation | [`ai-brain mcp`](#local-agent-access) | Plan, domain, units and approved fields |
| Calculate a value | [`ai-brain ask`](ANALYTICS.md#run-it) | Authorized result rows, calculation and quality information |

The two assistant interfaces have separate tools. Configure only the one needed for the task. Deleting a private calculation mapping has no effect on reviewed answers in team spaces.

## Find a calculation

Complete the [analytics setup](ANALYTICS.md#run-it) and [steward review](CONTEXT.md#try-it-with-the-bundled-binary) first. Use the reader's credentials. This example assumes the steward has approved the worklog matter column and effort guidance.

```sh
body='{"question":"Break down effort by matter","group":"matter","source":"example","limit":1}'
api "$reader" POST analytics/knowledge "$body" | jq
```

The example returns a candidate for the five matters with the most recorded minutes. Inspect the limit. If the request needs *every* matter, decline this suggestion and choose an appropriate plan. A candidate is a lead for a person to check. Each item has a generated description, canonical SQL, domain, metric, source, review version, revision and expiration time. Examples and shared plans have a citation ID. Private plans omit it. The response contains no data rows or executable selection handle.

`POST /v1/analytics/knowledge` accepts a required `question` of up to 512 bytes. Restrict the search with any of the following fields.

| Field | Values |
| --- | --- |
| `domain` | `holdings`, `activity`, `effort` |
| `source` | `example`, `shared`, `personal` |
| `group` | `matter`, `kind`, `day`, `month`, `quarter`, `year` |
| `kind` | `file`, `chat`, `project` |
| `limit` | 1 through 10, default 5 |
| `if_snapshot` | Opaque 64-character lowercase hex value returned by this endpoint |

The action indicates what to do next.

| Action or status | Reader decision |
| --- | --- |
| `direct_plan` | A reviewed example or confirmed interpretation resolved. Preview the same question. |
| `review_plan` | Inspect metric, predicates, group and limit. Ask a more specific question or use a [reviewed proposal](CONTEXT.md#how-routing-works). |
| `insufficient_evidence` | Stop. Request clarification or ask the steward for guidance. A source or field restriction never broadens the search. |
| `unchanged` | The visible response still matches the supplied snapshot. No items are retransmitted. |
| HTTP 422 | Use the built-in question directly or clarify the measure. |
| HTTP 403 or 409 | Resolve missing permission or a stale review. Discard old selections. |

For a known example, check the plan first. This operation can scan the authorized relation to enforce its input limit. It does not produce result rows. Execution is a separate authenticated request that reevaluates permission, ethical walls and quality.

```sh
question='{"question":"Which five matters took the most time?"}'
api "$reader" POST analytics/plan "$question" | jq
```

Check the metric definition and units. For a reconciled period, require verification on preview and execution. Preserve the query ID after execution for [corrections](ANALYTICS.md#personal-query-memory). Stewards review [recurring corrections](ANALYTICS.md#collective-proposals-from-recurring-corrections) and [paired reader assessments](ANALYTICS.md#measuring-collective-learning-accuracy) separately.

## Retrieval and freshness

1. Resolve an exact or remembered plan first. A filter that excludes it yields an empty result. Otherwise restrict retrieval to the routed domain or active domains under the current grant. Built-in questions stay on the direct planner.
2. SQLite selects private rows for this actor and approved shared rows under the current revision and review version. Validate the compiled plan against visible fields, dismissed interpretations, supported intent and dates. Recognized explicit exclusions or conflicting breakdowns block approximate suggestions. Natural language coverage is limited.
3. Deduplicate identical SQL within each domain, preferring personal, shared and example sources in that order. Rank eligible shapes by the requested measure, grouping and kind. Favor plans without extra dimensions, filters or smaller limits. The lexical tool abstains on zero overlap. The embedding path may still try non-lexical wording. Its 32-candidate limit per domain applies after filtering and ranking.
4. `score_kind` distinguishes an exact route, lexical ordering and optional local cosine similarity. None estimates correctness. [Embedding suggestions](ANALYTICS.md#local-embedding-search) require deliberate confirmation and a fresh check of the candidate set.

A snapshot is an authenticated digest of this actor's request and visible response, including the source and grant generations of returned items. It only saves response bytes. The server rechecks access and reconstructs the set every time. A snapshot gives no access and says nothing about whether result rows changed. Discard it after the request session. Never serve stored answers on the basis of an unchanged snapshot.

The schema v11 migration issues a unique generation to each existing dataset grant. Insertion or renewal replaces it. Revocation removes it. A matching user and expiration alone cannot revive an old selection. The token, selected source, domain review and dataset grant must remain current. This is local consistency within a SQLite transaction. There is no distributed replication guarantee.

## Forget private mappings

An authenticated `DELETE /v1/analytics/memory` with no body clears that caller's personal plans, dismissals and the live link used to count contributions. The response reports `removed`. A repeated call returns zero unless new interpretations were learned. A formerly dismissed candidate can be offered again. This operation leaves other accounts, approved guidance, pending nominations, historical feedback, audit records and backups intact. It does not promise secure erasure of stored bytes. A steward can withdraw shared guidance separately.

## Local agent access

The optional `mcp` subcommand speaks [MCP over standard input and output](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) using the [2025-11-25 lifecycle](https://modelcontextprotocol.io/specification/2025-11-25/basic/lifecycle). Run one process per trusted user on the host, as a client of the service socket. Keep the agent outside the service account. Use a private, single-link 0600 regular file owned by the client for a short-lived reader credential. Choose trusted parent directories and a trusted socket. Restart the process after rotating the credential.

```sh
WALLCHECK_TOKEN_FILE="$HOME/.config/wallcheck/reader.token" \
  ai-brain -socket /run/wallcheck/api.sock mcp
```

Configure that command, arguments and environment in a trusted local client. The adapter supports initialization, ping and [tool listing and calls](https://modelcontextprotocol.io/specification/2025-11-25/server/tools). Each JSON frame occupies one line under 32 KiB. Operations run serially with an eight-second HTTP timeout.

- `wallcheck_evidence` accepts the knowledge filters except `if_snapshot`. It omits the snapshot from the result.
- `wallcheck_preview` accepts only `question` and an optional `require_verified` boolean. Its projection removes the steward identity and internal trace.

These tools can write audit events. They expose no execution, raw SQL input, administrative action, arbitrary URL, user override or file access. A client sees questions and controlled plan metadata. Use a trusted client and model, review tool calls, and restrict logs. Keep confidential values out of prompts. The server cannot control what another process forwards.

## Verification

Run `make evals`. The [retrieval cases](knowledge_test.go) and [tool tests](mcp_test.go) produce `dist/knowledge-scorecard.json` alongside the analyst scorecard. Inspect top results, abstentions, scope, freshness, retention, migration and transport failures separately. The package build adds a socket test against a staged installation. These are synthetic checks. Establish an independent evaluation set and acceptable error rates for each deployment.

## Design references

| Engineering choice | Source |
| --- | --- |
| Filter before top-k, including when many recent personal entries compete with one relevant example | [turbopuffer on native filtering](https://turbopuffer.com/blog/native-filtering) |
| Bind a selection to an issuance of the caller's grant and recheck it in the same transaction | [Pang et al. on Zanzibar](https://www.usenix.org/system/files/atc19-pang.pdf) |
| Route well-defined requests directly, surface uncertainty and let a reader verify the calculation | [DoorDash on Vera](https://careersatdoordash.com/blog/inside-vera-doordashs-data-agent/) |
| Verify eligible Git blobs at a pinned commit and require a trusted digest before reusing a static index | [Cursor on secure codebase indexing](https://cursor.com/es/blog/secure-codebase-indexing) |
| Deduplicate before encoding, partition by tenant and skip reparsing unchanged sources | [Notion on vector search](https://www.notion.com/blog/two-years-of-vector-search-at-notion) |
| Age out live personal knowledge, let readers forget mappings and make shared changes reviewable | [Notion on agent memory](https://www.notion.com/blog/building-shared-memory-for-ai-agents-in-notion) |
| Keep score meanings distinct and report provenance and permission scope | [Alaan on retrieval quality](https://engineering.alaan.com/blog/how-we-built-alaans-brain) |
| Compose a reviewed workflow from finding a plan, previewing, confirming and correcting it | [Meta on expert knowledge](https://engineering.fb.com/2026/09/02/ml-applications/organizational-second-brain-ai-learns-from-experts/) |
| Keep graph analysis scoped to its repository and expose narrow tools to agents | [Dropbox on graphs and MCP](https://dropbox.tech/machine-learning/vp-josh-clemm-knowledge-graphs-mcp-and-dspy-dash) |
| Measure retrieval, abstention and response behavior independently | [Dropbox on conversational evaluation](https://dropbox.tech/machine-learning/practical-blueprint-evaluating-conversational-ai-at-scale-dash) |
| Validate intent and evidence before handing off to a second authorization and plan check | [Uber on agentic retrieval](https://www.uber.com/us/en/blog/enhanced-agentic-rag/) |
| Route uncertain cases to people and measure reviewed corrections over time | [Uber on Genie](https://www.uber.com/us/en/blog/genie-ubers-gen-ai-on-call-copilot/) |
| Reuse the same governed API behind the CLI and a limited tool adapter | [Stripe on Kai](https://stripe.dev/blog/meet-stripes-knowledge-ai-platform) |

This implementation targets the bounded AI Brain catalog on a single Linux host. It uses deterministic local retrieval and optional transient embeddings. Distributed vector infrastructure, remote connectors, trained ranking models and unattended actions are outside this release.
