# AI Brain developer tools for source inspection

Use this guide to trace the research endpoint and inspect how a change affects source withdrawal. For employee questions, start with the [team guide](https://github.com/th3nolo/ai-brain/blob/main/GUIDE.md).

This developer tool looks up behavioral examples at a single Git revision. Select the checkout and revision explicitly. Run it on a trusted repository, separate from the service account. The service API, customer database and analyst tools have no dependency on this index. Treat both the index and search results as repository data.

## Look up AI Brain behavior

Build from the AI Brain root with `make build`. Use Python 3.12 or newer. The search command uses the standard library.

```sh
umask 077
mkdir -p dist
./ai-brain -behavior map >dist/behavior.json
python3 tools/behavior/knowledge.py search dist/behavior.json 'TestBrainLifecycle research' --limit 1500
python3 tools/behavior/knowledge.py search dist/behavior.json 'TestBrainConflict' --json
```

The Linux package includes the Python files in `engineering/`. From an extracted release, run the packaged binary in the repository root and point Python to `engineering/knowledge.py`. To use a historical snapshot, append its full commit ID to the map command. A source-only map has no behavioral index and is rejected by search.

The optional `wallcheck.behavior` section records root Go guard conditions with leading returns, test failure conditions, selected expectations and HTTP status checks. It keeps the function, physical source line, kind and links to known definitions. The scanner recognizes the project's five-argument test helper. Literal paths link only when they match one registered route. Dynamic paths, ambiguous routes and query parameters do not create handler links. The output excludes raw fixture values, string literals, test messages, request bodies and SQL text. Unknown expressions render as an ellipsis. Refer to the actual tests and handlers for details. Some links represent a call elsewhere in the enclosing function.

## Index an infra-lens checkout

The additional connector needs Git, Node 22 or newer and the locked Acorn parser. Install dependencies in this directory. This example runs from the AI Brain source root. From an extracted package, replace `tools/behavior` with `engineering` and create the dist directory before indexing.

```sh
npm ci --prefix tools/behavior --ignore-scripts
repo=../infra-lens
sha=$(git -C "$repo" rev-parse HEAD)
python3 tools/behavior/knowledge.py index "$repo" "$sha" "dist/infra-$sha.json"
python3 tools/behavior/knowledge.py search "dist/infra-$sha.json" 'runtime sibling CMake ownership' --json
python3 -m unittest discover -s tools/behavior
```

The indexer reads immutable Git blobs from an explicit allowlist. It accepts a full commit ID and creates a new output file. It parses allowlisted source and tests, extracts short sections of Markdown and reads summaries and filenames for up to 60 first-parent commits ending at the selected revision. It never runs the indexed programs. Unlike the redacted AI Brain map, this connector emits actual code snippets, assertion text, documentation and change summaries. Index only trusted material that every recipient can read. Keep output outside any web root. Use separate indexes for separate access scopes.

## Search behavior

Inspired by [How We Built Our Knowledge Base at Cerebras](https://www.cerebras.ai/blog/how-we-built-our-knowledge-base), the tool records evidence in a shared schema and combines exact identifiers, phrases, term rarity, contract matches, connected symbols and historical recency. Reciprocal rank fusion uses a constant of 60. A deterministic reranker limits repetition, includes related definitions and caps output at 5,700 characters. A query returns raw evidence with citations, retrieval ranks and a revision when requested as JSON. Scores express relative relevance, never confidence or authorization.

The adapter is local. It does not use a hosted embedding service, external model, Slack connector, customer access rules or shared index. A past assertion can conflict with a proposed change. Always confirm it with current source and tests. The developer tool supports the repo's named project layouts only.

## Verify and reuse a snapshot

Use a trusted, independently recorded SHA-256 digest and the expected full commit to pin the file at search time. Create a new artifact for each revision. The example assumes the old file is trusted and the recorded digest is already available in the environment.

```sh
python3 tools/behavior/knowledge.py search old.json 'scope' --revision "$old_sha" --sha256 "$trusted_digest"
python3 tools/behavior/knowledge.py index "$repo" "$sha" new.json --reuse old.json --sha256 "$trusted_digest"
```

The connector reads regular blobs at the target commit. It limits individual entries to 2 MiB, the total to 32 MiB and the file count to 512. A digest mismatch stops the operation. Matching source paths, byte digests and parser identity allow reuse of the static analysis. Changed sources trigger a complete parse. The connector always replaces change summaries with the target revision's first-parent history. This avoids relying on a cache for permission and protects against accidental mixing of generations. A digest alone cannot establish who created a file or authorize a reader. Keep the input and index in the same trusted repository scope.

## Run one contract

A contract refers to the original named test. Each rule cites a physical assertion in that test. Its ID starts with `C` and binds the path, whole test file SHA-256 and name. A changed test file requires a new index. The full index digest and commit must come from a trusted source. The short ID alone conveys no trust.

- In AI Brain, a test failure guard or successful HTTP expectation is an invariant for the fixture. A 4xx or 5xx expectation supplies a counterexample to accepting that request. These redacted rules preserve the expected status or a failure condition.
- For infra-lens, the extractor recognizes single, literal top-level names using `node:test` and direct equality assertions from `node:assert/strict`. It records fixture context, expected value and a contrasting result. False, null, undefined, zero and empty arrays are tagged as counterexamples. For example, an empty result on an unsupported file contradicts a claim that every file produces a match. These categories are heuristics. A zero can be an ordinary result.
- The contrasting result is generated. It is never injected into production code or used to grade a change. The runner executes the original test, including setup and all its assertions. A passing test does not show that every branch ran or that the requirement still applies.

Use a trusted, quiescent checkout and a low-privilege Linux worker with Bubblewrap, user namespaces and a merged /usr layout. For AI Brain, install the Go toolchain, C compiler, SQLite module cache and build prerequisites first. For infra-lens, install a system Node 22+ and Git. Some tests need additional tools or fixtures outside the snapshot. See the developer test execution section in SECURITY.md.

From the AI Brain root, after building a trusted binary, run the following. This example pins a graph you just generated locally. For a transferred graph use the digest from the trusted publisher.

```sh
umask 077
mkdir -p dist
sha=$(git rev-parse HEAD)
index=dist/behavior.json
./ai-brain -behavior map "$sha" >"$index"
digest=$(sha256sum "$index" | cut -d' ' -f1)
key=$(jq -er '.wallcheck.behavior.contracts | to_entries[] | select(.value.name=="TestBrainLifecycle") | .key' "$index")
python3 tools/behavior/knowledge.py check "$index" "$key" --repo . --revision "$sha" --sha256 "$digest"
```

For infra-lens, choose an ID returned by `search` and substitute the pinned index, checkout and revision from the indexing example. Add `--with-edits` to include changes to existing production files when HEAD matches the selected revision. The overlay includes root Go and SQL files and internal/engineering Go sources, or direct infra-lens/src and bin modules and the organization checker. Tests stay pinned. New files are omitted. A missing tracked production file stops replay. The JSON receipt lists changed paths and byte digests. Only `pass` exits zero. A timeout or unavailable runner leaves the result unknown. A test failure requires inspecting the cited test. Test output stays out of the receipt.
