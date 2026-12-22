# AI Brain for maintainers

An employee asks why Atlas moved to durable queues. Use [team research](BRAIN.md) to find the decision and its owner. A maintainer investigating how that question reaches the search index can use the offline source map below.

These optional tools inspect a trusted checkout. They cannot open employee data or publish answers. The API has no access to this index. Historical change experiments measure developer tasks. For the quality of employee answers, use the [pilot criteria](GUIDE.md#run-a-useful-pilot).

## Inspect the packaged map

Open `engineering/wallcheck-studio.html` from the extracted CI archive in an offline browser. Select **HTTP routes** and inspect **http.go**. For example, follow `POST /v1/brain/research` to `research` in `brain_research.go` and then inspect the related calls and SQL. Each entry in the node notes gives the use site and definition at the revision shown in the map. The JSON contains all sites even where Studio groups several under one edge. The license for the embedded viewer accompanies it. These files stay in the archive, outside the service installation.

The graph describes code within one service. Each node represents a source file. A line between two nodes is a reason to inspect both. A path between files cannot establish the order of calls, a running connection or who can read a record. Use the actual policy and API tests to check a change. Hosting, capacity, cost and compliance remain unassessed.

## Rebuild from a checkout

Use a full, trusted clone of this repository on Linux. Run from the root with a recent Git supporting `--no-lazy-fetch`. Use a developer account, separate from the service account. The CLI reads committed objects. Uncommitted edits are invisible.

```sh
make build
mkdir -p dist
./ai-brain map >dist/source.json
jq '.wallcheck.links[] | select(.subject | startswith("POST /v1/brain/research "))' dist/source.json
./ai-brain replay >dist/replay.json
jq '{planner, gradedMerges, incompletePairs, better, tied, worse, macro}' dist/replay.json
```

Pass a full 40-character commit ID to `ai-brain map` to inspect an earlier revision. For Studio and the combined Linux archive, install Node.js 22 or later on the build host and use the pinned [infra-lens tree](https://github.com/th3nolo/infra-lens/tree/5c248cf13e4770eda82d97a4aebebfeaa91c9d92).

```sh
git clone https://github.com/th3nolo/infra-lens.git ../infra-lens
git -C ../infra-lens checkout --detach 5c248cf13e4770eda82d97a4aebebfeaa91c9d92
export INFRA_LENS_ROOT="$PWD/../infra-lens"
make package
lens="$INFRA_LENS_ROOT/infra-lens/bin/infra-lens.mjs"
node "$lens" path --spec dist/infra-spec.json --from http --to analytics --json
node "$lens" blast-radius --spec dist/infra-spec.json --node analytics --json
```

`make studio` rebuilds just the binary and developer artifacts. CI checks out both repositories, runs the pinned renderer from an archive of its commit, validates the layout strictly, checks a real route and impact query, and runs the replay. Missing history or incomplete pairs fail the build. The score itself has no passing threshold. A local `make package` without `INFRA_LENS_ROOT` includes both developer commands and this guide but omits the rendered artifacts and replay report. The service requires neither Git nor Node.

## What a map contains

[The indexer](internal/engineering/index.go) parses non-test Go files in the root package. It indexes named functions and root SQL table and view declarations, then resolves cross-file function calls, literal route registrations, simple SQL name references and literal embeds. Only paths of embedded guidance are used. It skips tests, nested packages including the evaluator, arbitrary configuration, database files and working tree contents. The exporter emits selected identifiers, paths, literal route patterns and physical line numbers. Treat those as source information with the same audience as the repository.

The result is an authored [infra-lens](https://github.com/th3nolo/infra-lens) v2.3 source view. The `wallcheck.links` extension records individual sites and definitions. The validator checks the view structure. AI Brain checks the cited symbols against physical lines in the same Git blobs before emitting a graph. An embed points to the start of its file. The indexer omits indirect calls and method dispatch. SQL patterns can miss dynamic statements or match comments. Local reachability, branch conditions, trigger execution and authorization require independent review.

## Look up behavioral evidence

From the repository root, run the optional export and search with Python 3.12 or newer.

```sh
umask 077
mkdir -p dist
./ai-brain -behavior map >dist/behavior.json
python3 tools/behavior/knowledge.py search dist/behavior.json 'TestBrainLifecycle research'
```

In the combined archive use the binary from a trusted AI Brain checkout directory and point Python to the packaged `engineering/knowledge.py`. The exporter reads committed Go files, including root tests only when explicitly enabled. It records a limited expression vocabulary, status checks and matching handler references in `wallcheck.behavior`. A placeholder denotes omitted values. No raw fixture or request contents enter this map. The default map, replay inputs and API stay unchanged. This is static evidence and can miss indirect control flow.

An invariant describes what a specific fixture expects. A counterexample records a boundary case such as an HTTP refusal. Each linked rule refers to a named test, its path and its exact file digest. To run a selected test in a disposable Linux namespace, use the [contract replay instructions](tools/behavior/README.md#run-one-contract). Indexing and searching remain static.

See `tools/behavior/README.md` in the source tree, or `engineering/BEHAVIOR.md` in the archive, for the optional infra-lens indexer. Its allowlisted code, test and document excerpts require the same permissions as the source repository.

## What the experiment measures

This is a narrow adaptation of [Grab Engineering's merged-change replay](https://engineering.grab.com/replaying-merged-changes-knowledge-base-coding-agents-better). It measures the first three existing files selected for investigation. It does not grade a free-form plan, generate a patch or run historical software.

1. Review a short statement of the need for each two-parent merge in [cases.json](internal/engineering/cases.json). Remove filenames, solution details and links.
2. Reconstruct a fresh index from the first parent of each merge. The baseline planner sees the request and candidate paths with function, table and view names. The paired run additionally sees that parent's static references. Neither input carries commit IDs, commit messages, the repository, the diff or the current graph.
3. Pick exactly three distinct existing root service files per run. The default deterministic ranker counts distinct request terms in the evidence for each file. It splits identifiers, drops short terms, strips trailing s and breaks ties by path. Both runs use the same algorithm.
4. Only after all predictions for that merge, compare with its first-parent diff. Added root service files are listed separately. Renames count as deletion and addition. Tests, nested tooling, docs and deployment files are outside the score.
5. Precision divides hits by three. Recall divides hits by the number of changed existing candidates. Average complete pairs within each merge, then give each scored merge equal weight. Failed pairs have no hit count and contribute to neither mean. A failed replay writes a partial scorecard for planner failures and exits nonzero.

### First four public merges

| Change | Existing files changed / eligible | Names alone | With references |
| --- | ---: | ---: | ---: |
| [Governed reports](https://github.com/th3nolo/ai-brain/pull/1) | 3 / 6 | 0 / 3 | 1 / 3 |
| [Account controls](https://github.com/th3nolo/ai-brain/pull/2) | 6 / 10 | 0 / 3 | 2 / 3 |
| [Dimensional metrics](https://github.com/th3nolo/ai-brain/pull/3) | 6 / 11 | 1 / 3 | 2 / 3 |
| [Analyst guidance](https://github.com/th3nolo/ai-brain/pull/4) | 5 / 13 | 1 / 3 | 2 / 3 |

Precision was 16.7% with names and 58.3% with references. Mean recall was 9.2% and 35.0%. Drawing three distinct files uniformly would give **50.8% expected precision** and **32.6% expected recall**. For each merge those expectations are changed files divided by candidates and three divided by candidates. This matters because the changes were broad and the original service was small.

Four retrospective examples provide little evidence about future work. A frequently edited file may be an easy guess. A valid alternative solution may touch other files. Keep these cases as regression examples. For stronger evidence, freeze the planner, collect new requests before implementation, add smaller changes, evaluate on unseen merges and have reviewers assess the proposed steps separately. Keep this report separate from the [analyst evaluations](CONTEXT.md).

### Optional local model

With a trusted, network-isolated Ollama runtime on loopback and a local model supporting [structured outputs](https://docs.ollama.com/capabilities/structured-outputs), set `MODEL` to the installed name.

```sh
./ai-brain -model "$MODEL" replay >dist/model-replay.json
```

Each merge gets three paired trials with matched seeds and alternating order. Requests use separate chats, a 60-second limit per call, a 16,384-token context and 128 output tokens. The client contacts only `127.0.0.1:11434`, disables HTTP proxy and redirects and supplies no tools or credentials. The runtime can still log or forward input. Disable cloud access there, review the model and record its exact digest and runtime version with any published results. Validate that prompts fit the chosen model. The evaluator keeps validated file choices and generic failure labels. CI uses synthetic model replies for protocol tests and the deterministic ranker for the published comparison.
