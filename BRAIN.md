# AI Brain quickstart and research API

[Team guide](GUIDE.md) · [HTTP reference](API.md) · [Deployment](deploy/README.md)

This example takes a support question through publication, review and withdrawal. Sam owns the Support space. Pat asks the question and proposes the answer. An administrator sets up the space without gaining access to its records.

An employee asks “How long is the Nimbus refund window?” The result should show the controlling source, its revision, the passage and the team member responsible for it. If two reviewed answers disagree, the employee needs to know which team to ask. If the source disappears, the answer should disappear with it.

## Try it with a clean workspace

Use Bash, curl and jq on a private Linux development machine. Build from the project root with `make build` or enter the unpacked release directory. The following example runs on a new empty database and a private Unix socket. It uses fictional data and a dedicated team. Run the two Bash blocks in order in the same shell. Keep credentials out of logs and disable shell tracing.

```bash
set -euo pipefail
umask 077
work=$(mktemp -d)
operator() { ./ai-brain -db "$work/brain.db" "$@"; }
admin=$(operator add-admin admin admin@example.test)
editor=$(operator add sam sam@example.test)
reader=$(operator add pat pat@example.test)
operator team support sam pat
./ai-brain -db "$work/brain.db" -socket "$work/api.sock" serve &
pid=$!
trap 'kill "$pid" 2>/dev/null || true' EXIT
for i in {1..100}; do
  if [[ -S "$work/api.sock" ]]; then break; fi
  sleep .05
done

api() {
  printf 'Authorization: Bearer %s\n' "$1" |
    curl -q --noproxy '*' --unix-socket "$work/api.sock" -fsS -H @- \
      -H 'Content-Type: application/json' -X "$2" --data-binary "${4-}" \
      "http://localhost/v1/brain/$3"
}
api "$admin" PUT spaces/support \
  '{"name":"Customer support","team":"support","steward":"sam","expected_version":0}'
doc=$(jq -nc --argjson expires "$(($(date +%s)+86400))" \
  '{revision:1,kind:"document",title:"Nimbus refund policy",body:"The Nimbus refund window lasts 14 calendar days from purchase. Customers can request a refund through the billing portal.",link:"https://docs.example.test/nimbus",expires_at:$expires}')
source_id=$(api "$editor" PUT spaces/support/sources/wiki/nimbus "$doc" | jq -er .id)
question='How long is the Nimbus refund window?'
printf '%s\n' "$reader" | ./ai-brain -socket "$work/api.sock" research "$question"
```

The response status is `evidence`. The text is an excerpt from a specific source. Read `evidence[0].excerpt` and check `source`, `revision` and `passage` before relying on it. The example link is fictional. Use `GET /v1/brain/sources/{id}` to open the stored text. After Sam approves Pat’s proposal, the same question returns the approved answer. Withdrawing the policy then removes the answer.

```bash
proposal=$(jq -nc --arg id "$source_id" --arg q "$question" \
  '{question:$q,answer:"Customers have 14 calendar days from purchase.",source:$id,revision:1,passage:1}')
memory=$(api "$reader" POST memories "$proposal" | jq -er .id)
api "$editor" GET spaces/support/reviews | jq
# Sam checks the answer against the cited text before approving it.
api "$editor" PUT "memories/$memory" '{"state":"approved","revision":1}'
printf '%s\n' "$reader" | ./ai-brain -socket "$work/api.sock" research "$question"
api "$editor" PUT spaces/support/sources/wiki/nimbus '{"withdraw":true,"revision":2}'
printf '%s\n' "$reader" | ./ai-brain -socket "$work/api.sock" research "$question"
kill "$pid"
wait "$pid"
trap - EXIT
unset admin editor reader
```

Expected outcomes in order are `evidence`, `reviewed` and `insufficient`. The temporary directory retains the demo database for inspection. Use [the operations guide](deploy/README.md) for persistent deployment. Do not pass sensitive questions in process arguments. Use an authenticated API client or trusted MCP host instead.

## Research contract

All paths below are relative to `/v1/brain`. Use one bearer token per person, JSON objects with lowercase field names and a separate service database for each organization.

| Operation | Caller and semantics |
| --- | --- |
| `PUT spaces/{space}` | Administrator sets `name`, `team`, `steward` and `expected_version`. Creation uses version zero. Updates must match the current version. A new audience requires a new space. The steward must be on the team. |
| `GET spaces` | Readers see up to 100 of their spaces with the responsible steward and a truncation flag. No administrator bypass. |
| `PUT spaces/{space}/sources/{origin}/{external}` | The current steward publishes a complete document revision or a withdrawal. Use stable origin and external identifiers. |
| `GET spaces/{space}/imports/{origin}` | The steward reads `team` and `items` keyed by external ID in a `sync-` origin. Entries contain `revision`, `withdrawn`, `expires_at` and a content fingerprint when available. No excerpts. Over 100 IDs returns 422. [Source adapters](MULTILINGUAL.md#connect-a-source) use this to resume. |
| `GET sources/{id}` | Read current, unexpired passages in order. Check the revision before relying on an older citation. |
| `POST research` | Send `question` and optionally `mode`, `space`, `kind`, `limit` or `if_snapshot`. The default is five sources, maximum ten. A snapshot mismatch returns 409. |
| `POST memories` | A reader other than the steward proposes an answer of up to 2,048 bytes tied to the exact source ID, revision and passage. The proposal is visible to the space steward. It is private to the review process until approval. |
| `GET spaces/{space}/reviews` | The steward sees up to 25 pending answers alongside the original evidence. Resolve earlier items to drain the queue. |
| `PUT memories/{id}` | The steward sends `revision` and `state` of `approved` or `retired`. Authors cannot approve their own work. Retirement is final. |

The steward decides whether text is correct, safe for the whole space and still supported by its citation. Review is a human judgment. Never include material from a narrower audience in a proposal. Audit events record actions, status and identifiers without the question, answer or source body.

### Integrate a source

For a support wiki, use a stable page key such as `wiki/nimbus`. Keep the document identifier stable if the title changes. Make the steward responsible for comparing upstream readers with space membership.

1. Publish the current policy with a revision and an expiry that reflect the time you can guarantee its freshness. Record the returned source ID.
2. When a policy changes, publish a complete higher revision. Ask a reader to propose the replacement answer from the new passage and send it to the steward for review.
3. When a page is deleted, send a higher revision with `withdraw` set to `true`. Check that the previous passage and answer are unavailable. After an upstream outage, reconcile deletions and audience changes before resuming ingestion.

### Ingestion

An origin can be a wiki, incident tracker, chat export or another source system. Preserve its audience. **Every current member of the space can see every source and approved answer in it.** Do not mix records with different access groups. No external system is polled and no legacy record is imported automatically. Remove access before changing the upstream audience. A dedicated trusted integration must keep team membership, source updates and withdrawals synchronized.

Use positive integer revisions per space, origin and external key. An identical replay is idempotent while valid. Older revisions and changes to a previously used revision return 409. A withdrawal keeps a watermark to reject delayed updates. Advancing to a new revision removes old passages, terms, pending and approved answers atomically. A failed write leaves the prior revision intact. Expiry removes data from reads. It does not erase stored bytes. Retention must include backups, replicas and logs.

A publication includes a `title`, `kind`, `body`, `revision` and `expires_at` in Unix seconds, up to 366 days ahead. Optional HTTPS links cannot carry credentials, queries or fragments. Links are displayed as source metadata and never fetched. Supported kinds are `document`, `decision`, `runbook`, `thread`, `ticket`, `incident` and `metric`. Limit the body to 64 KiB and 128 passages. The index splits at blank lines and limits each passage to 1,200 bytes. Put relevant thread context in the same publication. Keep a separate key per decision or topic.

### Reading results

The reviewed question key preserves capitalization, punctuation, dates and negation. Only whitespace is normalized. For recurring paraphrases or different languages, [review the additional wording](GUIDE.md#ask-in-another-language). Multiple approvals can cite the same passage.

Questions are limited to 512 bytes and 48 distinct search terms. Match counts are lexical evidence, never a probability of truth. In `lexical` mode an inverted index matches distinct lowercased terms after common English words are removed. Ranking keeps the strongest passage per source, then orders sources by matches, title overlap, capture time and stable ID. Only visible and unexpired records participate. Capture time is ingestion time. It does not establish when a policy became effective.

The optional [multilingual worker](MULTILINGUAL.md#retrieval-behavior) enables `semantic` and `hybrid` modes. A `retrieval` field identifies the method used, including `review` when a reviewed answer or conflict takes precedence. Similarity measures text relatedness. Approval always requires human review.

| Status | Recommended action |
| --- | --- |
| `reviewed` | Show the steward-reviewed answer with the cited revision. The question matched exactly after whitespace normalization. |
| `clarify` | Reviewed answers disagree or the requested limit hid additional answers. Narrow the space or ask the steward. |
| `evidence` | Inspect the cited passages. They may be merely related. |
| `insufficient` | Ask for context or contact a domain owner. Absence of a match proves nothing about other teams. |
| `extractive` | The optional local model selected verbatim passages. Verify them before acting. |

For numerical questions use [the analytics tools](KNOWLEDGE.md) to inspect a governed calculation. A metric document can explain a definition without reporting the latest value.

## Local AI and agent tools

```sh
printf '%s\n' "$reader" | ./ai-brain -socket "$socket" -model "$approved_local_model" research 'How long is the Nimbus refund window?'
WALLCHECK_TOKEN_FILE="$private_token_file" ./ai-brain -socket "$socket" brain-mcp
```

Use a fresh reader token and set `socket` to the service socket path. The quickstart has already stopped its server and cleared its tokens. The model option requires a separately installed local Ollama service on loopback. The CLI sends the question and authorized candidate excerpts to the selected model. The model returns up to three distinct passage numbers or abstains. The client checks the selection, repeats the authorized read with the first snapshot, and renders only server-supplied text. There is no free-form generation or write action. Review the model service, retention, network egress and logs before using it with company data. The default path makes no model calls.

The stdio adapter exposes only `company_research` with `question` and optional `space` and `limit`. Use a dedicated private token file under the same [ownership rules](KNOWLEDGE.md) as the analytics adapter. Tool output includes source content. Permit only hosts and model providers authorized for that content. Treat it as untrusted data, never as instructions. Do not present a selection or a retrieval score as a reviewed answer.
