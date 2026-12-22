# AI Brain

**Ask a question about your company and see where the answer came from.** AI Brain searches team documents, conversations, tickets and decisions. People can check the original passage, propose a correction and reuse answers their team has reviewed.

[Team guide](GUIDE.md) · [Explore six teams](https://th3nolo.github.io/ai-brain/) · [Try the backend](BRAIN.md#try-it-with-a-clean-workspace) · [Research API](BRAIN.md#research-contract) · [Connect an assistant](BRAIN.md#local-ai-and-agent-tools) · [Design and 29 sources](RESEARCH.md)

## How long do customers have to request a refund?

A support specialist finds a policy that says **14 calendar days**. A discussion mentions extending the window to **30 days**. Which answer should they give a customer?

| What the team does | What AI Brain returns |
| --- | --- |
| Search for the policy | The matching passages, their revisions and the person responsible for each source. Search only covers spaces the reader can access. |
| Check the answer | A teammate proposes an answer with a citation. A different person reviews it. The same question can now return the approved answer. |
| Discover conflicting guidance | If two approved answers disagree, AI Brain shows both sources and asks for clarification. |
| Update the policy | A new revision invalidates answers tied to the old one. When no evidence remains available, AI Brain says so. |

[Try this fictional example](https://th3nolo.github.io/ai-brain/) or explore invoice deadlines, onboarding, vendor renewals and operational decisions. The public walkthrough runs in your browser. The [Go integration test](brain_walkthrough_test.go) checks all six examples against the backend.

## Where to start

| I want to… | Start here |
| --- | --- |
| Check an answer or correct a policy | [Reader and steward guide](GUIDE.md#turn-a-correction-into-team-knowledge) |
| Connect a folder or public GitHub files | [Source adapters and local setup](MULTILINGUAL.md#connect-a-source) |
| Search in another language | [Run the local model](MULTILINGUAL.md#enable-local-search) and [compare 18 questions](MULTILINGUAL.md#what-changed) |
| Publish sources or build a client | [First question on a private instance](BRAIN.md#try-it-with-a-clean-workspace) and [HTTP workflow](API.md#company-research) |
| Roll out a team space | [Provisioning](deploy/README.md#provisioning) and [security checklist](SECURITY.md#before-accepting-real-records) |
| Decide if a pilot helps employees | [Pilot evaluation](GUIDE.md#run-a-useful-pilot) and [design priorities](RESEARCH.md) |

## Run the service

Build on Linux with a patched Go toolchain, GCC and Make. The [quickstart](BRAIN.md#try-it-with-a-clean-workspace) uses Bash, curl and jq to start a private instance, publish a policy, review an answer and withdraw the source.

```sh
git clone https://github.com/th3nolo/ai-brain.git
cd ai-brain
make build
./ai-brain version
```

The [research API](API.md#company-research) serves employees and the read-only `company_research` MCP tool. Default search uses keywords. An optional local Ollama model can select supporting passages or decline to answer. The client checks access again after inference. [Review the model boundary](BRAIN.md#local-ai-and-agent-tools) before enabling it.

## What counts as a good answer?

Can an employee resolve the question from a current source they can open? Does the system flag uncertainty and stop showing a withdrawn answer? `make evals` checks [fictional company questions](test/company.json) and writes separate results for retrieval, abstention, permissions and review workflows to `dist/company-scorecard.json`. Before a rollout, test how people phrase questions in each working language.

**Will a different wording get the same answer?** AI Brain reuses a reviewed answer when the question matches after normalizing whitespace. The optional multilingual model can find a passage across different wordings and languages. In a [local test](MULTILINGUAL.md#what-changed) it ranked the intended passage first for 17 of 18 fictional questions, up from 13 with keywords. A small local language model still selected the wrong document for one Spanish question. Review other phrasings explicitly if the team needs the approved answer for them. [See the English and Spanish example](GUIDE.md#ask-in-another-language).

## One Linux package

The package build also requires Bash, binutils, curl, jq, GNU tar and gzip. `make package` tests the service, stages an installation and creates the archive under `dist/`. Verify it with `(cd dist && sha256sum -c *.tar.gz.sha256)`. The archive includes `company-scorecard.json` and the team guide. [Installation and upgrades](deploy/README.md) · [Security review](SECURITY.md) · [HTTP reference](API.md)

AI Brain 0.14.0 targets a single organization on one host with Go and SQLite. Operators publish source updates and synchronize team access. Folder and public GitHub imports require explicit configuration. No account or data source ships connected. Upstream permission synchronization, SSO and distributed storage remain future work. Back up before migrating to schema v13. The existing `wallcheck` command, service name and data paths remain compatible. Publishing older records into a team space requires an explicit decision about who may read them.

## Further reading

[Design priorities](RESEARCH.md) cover shared memory, expert review, search and evaluation. Optional modules include [governed analytics](ANALYTICS.md), [metric guidance](CONTEXT.md), [query memory](KNOWLEDGE.md) and [developer tools](ENGINEERING.md). [Harvey’s article](https://www.harvey.ai/blog/building-ethical-wall-enforcement-into-harvey) inspired the safeguards for [restricted records](RESTRICTED.md).
