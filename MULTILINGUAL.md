# Search across languages and connect a source

An employee asks “¿Cuándo vence la conciliación de facturas?” The checklist is in English. Keyword search misses it in this example. With the multilingual model, AI Brain retrieves the English passage about invoice reconciliation. The employee can open the citation, check the deadline and ask Finance to review a Spanish answer.

No account, directory, repository, credential or model endpoint is configured on installation. Start with generated data. Give each organization its own service and database. The [team guide](GUIDE.md) explains who may approve an answer.

## What changed

The [per-question report](test/multilingual-results.json) records a local comparison on the same six fictional English documents and 18 questions as the 0.13.0 baseline. We reran the old binary and checked the keyword counts against 0.14.0. The first table measures retrieval before anyone approves an answer. The intended passage must match the source and text. A search returns at most five sources here.

| Retrieval | Original English first | Paraphrase first | Spanish first | Total first | In top five | Unanswerable controls returning a candidate |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Keywords | 6/6 | 5/6 | 2/6 | 13/18 | 14/18 | 4/4 |
| Multilingual MiniLM | 6/6 | 6/6 | 5/6 | 17/18 | 18/18 | 2/4 |
| Hybrid | 6/6 | 6/6 | 5/6 | 17/18 | 18/18 | 4/4 |

We then asked a local [Qwen2.5 1.5B](https://ollama.com/library/qwen2.5:1.5b) model to select up to three passages or abstain. The production CLI checks every selection against authorized evidence and fetches the same snapshot again. This step runs before reviews, with no answer key in the prompt. The model never writes an answer or changes permissions.

| CLI with Qwen | Intended first selection | Wrong first selection | Abstained on answerable | Abstained on controls |
| --- | ---: | ---: | ---: | ---: |
| Keywords | 13/18 | 1 | 4 | 4/4 |
| Hybrid | 17/18 | 1 | 0 | 4/4 |

**The remaining error matters.** For “¿Por qué migró Atlas a colas persistentes?” the rollback procedure came first. Hybrid also found the migration decision. Qwen still chose the procedure. The language model filtered out distracting evidence on four controls, including a question about Nimbus pricing, but added no first-place successes over retrieval alone. No control received an approved answer. This is a single small, public exercise in two languages. It measures passage selection. It cannot establish general answer accuracy, safety or the performance of a deployment on employee questions.

The second retrieval pass approved only the six original questions, matching the previous exercise. First-place totals were unchanged. After separately approving all variants, each mode returned 18/18 reviewed answers. An outside reader got zero results across 18 questions in each mode. With every source withdrawn, each mode again returned zero results for all 18 questions.

## Enable local search

The Linux archive includes the worker and adapters. The installed copies live under `/usr/local/share/doc/wallcheck/tools`. Use a checkout or the unpacked archive for these commands. The test scripts require a checkout and `make build`. Python 3.12 was used for the local run.

First provision dependencies on a trusted machine. Only this step needs downloads. The [multilingual MiniLM model](https://huggingface.co/sentence-transformers/paraphrase-multilingual-MiniLM-L12-v2/tree/e8f8c211226b894fcb81acc59f3b34ba3efd5f42) and tokenizer are pinned by revision and SHA-256. The worker checks both files before loading them. For a restricted environment, verify and stage the files and Python wheels before allowing any data onto the host.

```sh
umask 077
work=$(mktemp -d)
python3.12 -m venv "$work/env"
"$work/env/bin/python" -m pip install -r tools/semantic/requirements.txt
bash tools/semantic/download.sh "$work/model"
"$work/env/bin/python" tools/semantic/worker.py \
  --model-dir "$work/model" --socket "$work/encoder.sock" &
worker=$!
```

Wait for `test -S "$work/encoder.sock"` to succeed. Keep the socket in a trusted, owned 0700 directory. Run the worker as the service identity. Disable network egress for the worker. A firewall or OS sandbox is appropriate for protected environments. The worker accepts only a list of texts and returns a versioned batch of normalized vectors. It has no need for API credentials.

### Reproduce locally

These commands create a disposable database, test identities and a private socket per run. They never discover or read a user's connected sources. The second command uses a generated expense policy. The optional `--public-github` switch for `source_check.py` also reads two public policies from a fixed GitHub Docs revision, then withdraws the imported data. The default test stays offline.

```sh
python3 -B test/question_check.py ./ai-brain --semantic-socket "$work/encoder.sock" > "$work/results.json"
python3 -B test/source_check.py ./ai-brain --semantic-socket "$work/encoder.sock"
```

To repeat the selection comparison, preinstall the model in a trusted local Ollama server on `127.0.0.1:11434` with cloud inference disabled. Use the fictional test only. This run used Ollama 0.40.19 and model digest `65ec06548149b04c096a120e4a6da9d4017ea809c91734ea5631e89f96ddc57b` at temperature zero. Ordering of ties, runtime versions and inference can affect the outcome.

```sh
python3 -B test/question_check.py ./ai-brain --semantic-socket "$work/encoder.sock" \
  --selector qwen2.5:1.5b > "$work/selection.json"
jq '.selection | map_values(del(.rows, .controls))' "$work/selection.json"
```

For an existing database, stop writers, make a verified backup and run `reindex` with the trusted worker. It resumes missing live passages and skips existing vectors. A fresh deployment can start with `serve` directly. Use the [provisioning guide](deploy/README.md#provisioning) for identities, team and space. These commands assume an operator-supplied absolute `state` directory, separate from test data.

```sh
./ai-brain -db "$state/brain.db" -semantic-socket "$work/encoder.sock" reindex
./ai-brain -db "$state/brain.db" -socket "$state/api.sock" \
  -semantic-socket "$work/encoder.sock" serve
```

Stop the worker with `kill "$worker"` after stopping the local service. A keyword-only deployment needs no Python model runtime. If indexing continued in keyword mode, run `reindex` before turning the model back on.

## Connect a source

Keep the manifest, approved export folder and tokens outside the repository. Use a separate manifest and a dedicated `sync-` origin per trust boundary. First confirm that **every member of the target team may read every selected document**. AI Brain enforces local team membership. The adapters do not mirror upstream ACLs. No private account integration runs in the background.

Start from `tools/sources/example.json`. Provision a space matching the manifest, with a steward on the named team. The sample uses space `library` and team `pilot`. Set `state`, `manifest`, `approved_folder` and `steward_token_file` to trusted absolute paths. Restrict the token file to its owner. Use a dedicated identity with read access only to approved exports.

```sh
python3 -B tools/sources/sync.py --socket "$state/api.sock" \
  --manifest "$manifest" --folder "$approved_folder" < "$steward_token_file"
```

- **Folder.** Only named UTF-8 Markdown and text files directly inside the supplied folder are eligible. No directory crawl. The adapter rejects symlinks, hard links, special files and documents over 64 KiB. An optional clean HTTPS `link` can point to the original. Local filesystem paths stay out of citations.
- **Public GitHub.** Use a separate manifest with an entry like the following and explicitly pass `--allow-public-github` on that run. Omit `--folder`. The [GitHub contents API](https://docs.github.com/en/rest/repos/contents#get-repository-content) sees the requested repository, file and ref. No authentication, proxy or redirects are used. Prefer a full commit SHA for a permanent citation. A branch follows updates and its link can change. Never send confidential identifiers to this provider.

```json
{"id":"policy","provider":"github","repo":"example/handbook","ref":"main","path":"policies/refunds.md","title":"Refund policy"}
```

**Lifecycle.** Each invocation checks the steward, expected team and current revision inventory before reading documents. Keep one writer per origin. An identical import skips processing until the final quarter of the configured lifetime. A content change or refresh publishes a new revision, invalidating previous reviews. Configure `ttl_hours` from 1 to 168, run more frequently than expiry and monitor failures. A revision conflict requires a fresh run. Each document commits separately. Rerun the manifest after a partial failure.

To remove a source, replace its entry with `{"id":"expenses","withdraw":true}`. Withdrawals run first. An omitted active entry stops reconciliation. A fetch failure leaves the last revision readable until expiry or withdrawal. Revoke access or withdraw immediately if upstream permissions change. Each origin supports up to 100 distinct IDs including withdrawal records. The server limits each source to 128 passages.

**Other systems.** Export only authorized text to a dedicated folder or implement a provider that sends the same [source events](BRAIN.md#research-contract). Map the source audience to a team, maintain a stable external ID and increasing revision, and propagate removals. Keep upstream credentials in that provider. The search service needs only the resulting authorized documents.

## Retrieval behavior

Use `mode` in `POST /v1/brain/research` or the `company_research` MCP tool. The CLI accepts `-retrieval lexical`, `-retrieval semantic` or `-retrieval hybrid` before `research`. The default is lexical without a configured worker and hybrid with one. Exact reviewed answers and conflicts come first. A paraphrase or translation can surface evidence without acquiring approval.

For each passage the encoder combines title and body, pools non-padding tokens across 128-token windows and normalizes a 384-dimensional vector. After inference the service repeats authentication and authorization. Only live passages in the requested audience, space and kind are scored. The best passage per source competes for the final limit.

Semantic search uses cosine similarity with a 0.35 minimum. Hybrid adds up to 0.08 for the share of query terms matched and also admits lexical hits below the threshold. The returned `similarity` is raw cosine. Neither score expresses the probability of a correct answer. A broad keyword match may be unrelated. Verify the passage or ask a steward.

This implementation scans at most 8,192 eligible passages per request. Narrow the space or kind on HTTP 422. A missing index returns 409 and requires backfill. An unavailable or invalid encoder returns 503 when needed. Failed publication preserves the preceding revision. Withdrawal works without inference. Treat the vectors, SQLite files, backups and any text visible to a local model as sensitive. Read the [security review](SECURITY.md) before using organizational data.
