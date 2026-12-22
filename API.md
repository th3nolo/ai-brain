# AI Brain HTTP API

Start with [AI Brain research, ingestion and memory review](BRAIN.md#research-contract) under `/v1/brain`. The transport and authentication rules here apply to that namespace too.

The Linux package listens on `/run/wallcheck/api.sock`. The development command defaults to `127.0.0.1:8080`. All routes except `GET /healthz` require `Authorization: Bearer <token>`. The local operator issues tokens with the CLI. User IDs in headers or JSON cannot select the acting user.

Send UTF-8 JSON objects with `Content-Type: application/json`. Use lowercase ASCII field names and unique keys. Supply each documented query parameter at most once. Only unencoded bodies are accepted. GET, HEAD and DELETE take no body. Maximum request size is 256 KiB. Successful calls return JSON with HTTP 200. Mutating link and share routes take an empty body. Identifiers for users, teams, and matters are 1–64 ASCII letters, digits, dots, hyphens, or underscores beginning with a letter or digit.

## Company research

A Support integration publishes a policy once and answers each request with the reader’s identity. The [runnable example](BRAIN.md#try-it-with-a-clean-workspace) creates the team, posts the policy and reviews the answer. The [request reference](BRAIN.md#research-contract) lists all nine operations, limits and required roles.

| Step | Endpoint | Client behavior |
| --- | --- | --- |
| Discover | `GET /v1/brain/spaces` | Offer the reader only spaces in the response. Check `truncated`. |
| Check import state | `GET /v1/brain/spaces/{space}/imports/{origin}` | The steward checks the team and up to 100 external IDs and revisions for a `sync-` origin. |
| Publish | `PUT /v1/brain/spaces/{space}/sources/{origin}/{external}` | A steward sends the current revision or withdrawal. Only publish if every member of the space may read the source. |
| Ask | `POST /v1/brain/research` | Use the reader’s token. Show the status, passages and source revisions. |
| Verify | `GET /v1/brain/sources/{id}` | Compare the current revision with the citation before displaying more context. |
| Correct | `POST /v1/brain/memories` | Submit one question and answer with the exact source, revision and passage. |
| Review | `GET /v1/brain/spaces/{space}/reviews` and `PUT /v1/brain/memories/{id}` | The steward checks the original passage before accepting or retiring a proposal. |

Example request body for `POST /v1/brain/research` after the policy is published and before it is withdrawn.

```json
{"question":"How long is the Nimbus refund window?","space":"support","kind":"document","limit":5}
```

Set `mode` to `lexical`, `semantic` or `hybrid` to select retrieval. The default is hybrid when a worker is configured and lexical otherwise. See [setup, scoring and errors](MULTILINGUAL.md#retrieval-behavior).

Preserve the distinction between `evidence` and a human-approved `reviewed` answer. For `clarify`, show competing claims or indicate additional results. For `insufficient`, ask for more context without hinting at hidden sources. A request with `if_snapshot` must repeat the question and filters. On a 409, discard the prior selection and fetch a fresh result. Never cache a response across readers. See [reading results](BRAIN.md#reading-results).

## Analytics

See [analytics and questions](ANALYTICS.md#http-api) for catalog reviews, expiring grants, work event ingestion, aggregate queries, and viewer-specific team reports. Analytics requires its own dataset grants and respects the underlying resource restrictions. Team space access alone grants no report access. The [metric and reconciliation API](ANALYTICS.md#canonical-metrics) covers named metrics, input checks, report quality requirements and correction feedback.

The [analyst context API](CONTEXT.md#api-additions) adds domain reviews, question routing, query previews and operational outcomes. Input limits also apply to existing reports.

## Policy management

The matter and resource operations below serve the [optional restricted records module](RESTRICTED.md). For team spaces use `PUT /v1/brain/spaces/{space}`. The audit stream covers both workflows.

| Method and path | Caller | Body or result |
| --- | --- | --- |
| `PUT /v1/matters/{code}` | Admin | Upsert `{"client":"Northstar","name":"Acquisition","description":"Asset purchase"}`. Description is optional. |
| `GET /v1/matters?q=term&after=code` | User | Search authorized metadata by code, client, name, and description. Admins can discover all metadata. |
| `GET /v1/matters/{code}/wall` | Admin | Current mode, version, and member IDs. Pending matters have version 0. |
| `PUT /v1/matters/{code}/wall` | Admin | Replace a policy with the object below. |
| `GET /v1/audit?after=seq` | Admin | Events ordered by sequence, including policy before and after values. |

```json
{"mode":"exclude","emails":["leo@firm.example"],"expected_version":0}
```

Use `include` to grant clearance only to named people, `exclude` to block those named, or `open` with an empty array to clear everyone. A successful write increments the version. Emails are trimmed and lowercased. Unknown addresses in an inclusion list are omitted and counted in the response. An unknown address in an exclusion list aborts the entire write. A failed or missing update leaves stored policy unchanged.

The caller pushes one complete snapshot per matter, up to 2,000 addresses. On conflict, reread the policy and reconcile with the source of truth. Blind retries with a newer version may overwrite a newer restriction. For an ambiguous network failure, inspect the wall and audit stream before retrying.

## Restricted content

`POST /v1/resources` creates an immutable resource owned by the caller and returns an opaque `id`. Pass one object per call. Replace the example IDs with prior responses.

```json
{"kind":"file","matter":"B","title":"Precedent","body":"The review window is 45 days."}
```

```json
{"kind":"project","matter":"A","title":"Deal room","restricted":false,"sources":["file_id"]}
```

```json
{"kind":"chat","matter":"A","title":"Timeline","body":"Review takes 45 days.","sources":["project_id"]}
```

| Method and path | Effect |
| --- | --- |
| `GET /v1/resources?after=id` | List readable titles, IDs, kinds and primary matters. |
| `GET /v1/resources/{id}` | Return authorized content and readable source summaries. |
| `PUT /v1/resources/{id}/sources/{source}` | Owner links a file to a project, or a file or project to a chat. |
| `DELETE /v1/resources/{id}/sources/{source}` | Owner detaches a readable source. Historical matter links remain. |
| `PUT /v1/resources/{id}/shares/user/{person}` | Owner grants access after a matter check. |
| `PUT /v1/resources/{id}/shares/team/{team}` | Owner grants access via a team. Every open checks membership and walls. |
| `DELETE /v1/resources/{id}/shares/{kind}/{target}` | Remove that user or team grant. Other grants can still apply. |
| `GET /v1/resources/{project}/context?q=review&limit=5` | Return readable matching files ranked by substring occurrences, breaking ties by ID. Limit is 1–10. |

Lists return at most 100 rows. Audit pages may stop earlier at a detail size of 1 MiB. Continue until an empty page. Pass the last ID or audit sequence in `after`. Text search uses SQLite’s built-in ASCII case folding. Projects and chats can each have 100 live sources. Project creation defaults to filtered mode. Restricted mode adds every file’s matter to the project gate. File grants remain independent of project grants.

A caller attaching a whole project to a chat must be able to read every file. A chat reader needs permission on the chat and clearance for every inherited matter. A separate grant is needed to see each source’s metadata. Owners also lose access when blocked.

When integrating a model, declare all inputs used by the derived work. Retrieve context immediately before use and discard it after the request. Link the project or all input files when saving the chat. The API cannot discover material copied outside this flow or recall bytes already delivered.

## Audit coverage

Successful writes, queries, resource opens, context retrieval, catalog, wall and list reads are audited in their authorization transaction. Access events include the actor, route template and primary object ID where applicable. Query events use the normalized plan. Handler denials after authentication record the route template and status. Analytical requests can also include a fixed outcome category. Rejected request values are omitted. A failed audit insert prevents a protected result from being returned.

Repeated identical work events do not create a second ingestion event. Audit exports, health checks, routing and transport errors, input errors before authentication and invalid credentials are outside this stream. Monitor those at the gateway. Keep audit exports protected.

## Errors

| Status | Meaning |
| --- | --- |
| 400 / 413 / 415 | Invalid request, oversized body, or wrong media type |
| 401 | Missing, invalid, expired, disabled, or replaced token |
| 403 | Insufficient role, disallowed review or blocked direct share. A blocked share omits the matter name. |
| 404 | Unknown or inaccessible content. Both return `{"error":"not found"}`. |
| 409 | Changed research snapshot, outdated source or review revision, stale wall version, source limit reached, metric version conflict, duplicate correction conflict or missing verified coverage |
| 422 | Unresolved exclusion list, ambiguous or unsupported question |
| 503 | Service busy or database operation failed |

`GET /healthz` checks database connectivity. It discloses no account or resource information.

## Analytics plans and private memory

Use [POST /v1/analytics/knowledge](KNOWLEDGE.md#find-a-calculation) to find authorized evidence and [DELETE /v1/analytics/memory](KNOWLEDGE.md#forget-private-mappings) to clear the caller's live mappings. The latter accepts no body or query parameters. Both require a bearer token and write an audit event.
