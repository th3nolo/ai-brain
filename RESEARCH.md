# AI Brain design review

**Start with a question an employee needs answered.** A support specialist asks how long a customer has to request a refund. The system finds the policy and discussion they can read, identifies the responsible team, and shows the exact supporting passages. When guidance differs, the system asks which context applies. A team member can propose the missing answer and a steward can approve it. When the policy changes, its old answers leave search.

The employee, subject expert and source operator are the primary users. Chat, command-line clients, MCP hosts and department-specific assistants are ways to reach the same knowledge. Source permissions, freshness and provenance are requirements for every release.

[Employee workflow](GUIDE.md) · [Current implementation](BRAIN.md) · [Pilot criteria](GUIDE.md#run-a-useful-pilot)

Read the first two sections as the product priorities. The remaining sections cover integration, data services and departmental extensions. A cited architecture is a design input. Each project decision identifies a capability or a proposed next step.

## 1. Ship the shared knowledge and review loop first

| Reading | Principle | Project decision |
| --- | --- | --- |
| [Notion · A new shape for work](https://www.notion.com/a-new-shape-for-work) | Build shared workspaces around durable objects and reusable workflows. Teams should be able to inspect the same sources as the assistant. | Team spaces, source records and a read-only research tool. Shared project workspaces with follow-ups are next. |
| [Alaan · How we built Brain](https://engineering.alaan.com/blog/how-we-built-alaans-brain) | Keep connectors thin and use one ingestion contract. Show ranking signals and gaps so unrelated scoring systems cannot silently override better evidence. | One revisioned source API. Passage match counts and title matches are explicit. Empty results trigger abstention. |
| [Notion · Shared agent memory](https://www.notion.com/blog/building-shared-memory-for-ai-agents-in-notion) | Preserve hard-won decisions across sessions and make stale memories removable. | Every shared answer cites one live passage. A withdrawal or revision invalidates derived answers. |
| [Meta · Organizational second brain](https://engineering.fb.com/2026/09/02/ml-applications/organizational-second-brain-ai-learns-from-experts/) | Separate expert knowledge from model reasoning. Review corrections and test their effects. | A reader proposes an answer. A different person with space stewardship reviews it. Test cases cover conflicting claims and retirement. Each department still needs an evaluation set reviewed by its own experts. |
| [Stripe · Knowledge AI Platform](https://stripe.dev/blog/meet-stripes-knowledge-ai-platform) | Let departments own their expertise and bring the same governed capability into existing work. | Spaces expose ownership. HTTP, CLI and a read-only MCP tool share one retrieval path. |
| [Ramp · Research](https://engineering.ramp.com/post/meet-ramp-research) | Preserve context across a line of investigation. Bring domain knowledge into the places analysts and requesters already collaborate. | Citations and a snapshot can be reused by clients. A first-party conversational workspace is a follow-up. |

## 2. Measure whether employees can rely on the answers

Build a departmental evaluation set before scaling. Include known answers, ambiguous questions, outdated policies, inaccessible sources, and questions for which the company has no answer. Reviewers should identify the correct revision and supporting passage independently of the retrieval output. Report source recall at five, grounded answer accuracy, correct abstentions, stale citations, unauthorized disclosures and resolution time separately. A permission leak or a withdrawn citation blocks release even when other measures improve.

| Reading | Principle | Project decision |
| --- | --- | --- |
| [Cerebras · Enterprise knowledge base](https://www.cerebras.ai/blog/how-we-built-our-knowledge-base) | Treat a thread as a connected unit. Combine exact identifiers, uncommon terms and semantic matches. | A thread is one source with ordered passages. Teams can use keyword ranking, local multilingual vectors or both. [The comparison](MULTILINGUAL.md#what-changed) includes out-of-scope controls and a persistent ambiguity. |
| [Dropbox · Dash context engine](https://dropbox.tech/machine-learning/vp-josh-clemm-knowledge-graphs-mcp-and-dspy-dash) | Connect identities, content and activity before exposing narrow tools. | Explicit links connect team, space, steward, source, revision, passage, review and answer. Cross-source entity resolution remains open. |
| [Uber · Enhanced agentic retrieval](https://www.uber.com/us/en/blog/enhanced-agentic-rag/) | Route uncertain questions and verify the evidence before presenting a result. | Separate reviewed answers, conflicting advice, candidate evidence and insufficient evidence. The local model can select existing passages only. |
| [Uber · Genie](https://www.uber.com/us/en/blog/genie-ubers-gen-ai-on-call-copilot/) | Start with recurring operational questions and send gaps to the people maintaining the runbook. | Incident and runbook source kinds, named stewards and a review queue. No automated incident actions. |
| [Dropbox · Conversational evaluation](https://dropbox.tech/machine-learning/practical-blueprint-evaluating-conversational-ai-at-scale-dash) | Evaluate retrieval, reasoning and user-visible quality separately. | Integration tests exercise retrieval, coverage, conflicts, revocation and model output validation. Production relevance needs expert labels. |
| [DoorDash · Vera](https://careersatdoordash.com/blog/inside-vera-doordashs-data-agent/) | Give domain owners responsibility for evaluating the questions their colleagues actually ask. | Maintain per-team question sets with expected evidence, abstention and forbidden sources before expanding the rollout. |
| [incident.io · Data agent evaluations](https://incident.io/blog/evals-for-agentic-data-systems) | Turn failures into replayable cases and test factual outcomes. | Use the existing calculation checks for metrics. Add missed questions to the department benchmark only after redaction and review. |
| [nao · Testing analytics agents](https://getnao.io/blog/analytics-agent-benchmark-context-stack/) | Compare results with independently known answers. | The existing metric suite tests calculations independently of their presentation. Apply the same principle to evidence selection. |

The [six-team question exercise](GUIDE.md#ask-in-another-language) separates finding the intended passage from returning a reviewed answer. Start multilingual pilots with questions collected in each team's own words. Track retrieval misses even when a steward later adds an explicit mapping.

## 3. Add channels and specialist capabilities to that foundation

| Reading | Principle | Project decision |
| --- | --- | --- |
| [Cloudflare · Internal AI engineering stack](https://blog.cloudflare.com/internal-ai-engineering-stack/) | Centralize tool discovery, identity and service ownership. Keep developer tooling a specialization. | A narrow company research capability runs separately from analytics tools. A central tool registry and identity federation are future work. |
| [Shopify · Under the River](https://shopify.engineering/under-the-river) | Separate the conversational agent, execution environment and credentials. | Research cannot execute code or write to a source. Executable repository contracts use separate disposable Linux sandboxes. |
| [Cloudflare · Unified data platform](https://blog.cloudflare.com/our-unified-data-platform/) | Use governed data and layered context for numerical questions. | Keep analytics as a distinct tool backed by the catalog, grants and audit events. A retrieved paragraph cannot establish a live business metric. |
| [Anthropic · Self-service analytics](https://claude.com/es/resources/articles/how-anthropic-enables-self-service-data-analytics-with-claude) | Give the assistant explicit definitions, examples and query guidance for non-specialists. | Retain the reviewed metric registry, example pairs and plan inspection. |
| [Spotify · Encoding domain expertise](https://engineering.atspotify.com/2026/6/encoding-your-domain-expert-the-context-layer-behind-spotifys-data-assistant) | Scope context to domains with an accountable owner and visible health. | Use space stewards, expiry and current revisions. Per-domain health dashboards are a follow-up. |
| [incident.io · Agentic data analyst](https://incident.io/blog/agentic-data-analyst-pt-i) | Document the exceptions that turn a plausible query into a correct one. | Review definitions and calculation examples separately from narrative answers. |
| [Dimensional modeling](https://en.wikipedia.org/wiki/Dimensional_modeling) | Give a calculation an explicit grain, facts and dimensions. | Reuse inventory and worklog facts and the calendar dimension. Extend to revenue or support after owners agree on semantics. |

## 4. Enforce access now and benchmark infrastructure choices later

| Reading | Principle | Project decision |
| --- | --- | --- |
| [turbopuffer · Native filtering](https://turbopuffer.com/blog/native-filtering) | Apply eligibility constraints before limiting results. Measure retrieval with selective filters. | SQL joins the caller’s current team access before ranking. Tests put twelve stronger hidden records ahead of one visible match. |
| [Pang et al. · Zanzibar](https://www.usenix.org/system/files/atc19-pang.pdf) | Treat current relationships and consistency as part of a safe read. | One transaction checks team membership. Recheck after model inference. A single SQLite database provides no distributed consistency guarantee. |
| [Harvey · Ethical wall enforcement](https://www.harvey.ai/blog/building-ethical-wall-enforcement-into-harvey) | Maintain access restrictions on derived artifacts. | The existing restricted-resource workflow remains available for regulated teams. Company research uses explicit team spaces. It never automatically indexes legacy files, chats or matter metadata. |
| [Notion · Two years of vector search](https://www.notion.com/blog/two-years-of-vector-search-at-notion) | Optimize measured tenant workload, deduplication and filtered retrieval before buying capacity. | Benchmark indexing time, filtered recall, query latency, deletion lag and cost on real tenant sizes first. |
| [Xerj · Search alternatives](https://xerj.org/compare/turbopuffer-alternatives-2026) | Use the vendor comparison as a shortlist and verify claims independently. | Compare the SQLite baseline against self-hosted and managed candidates under the same permissions, cold-cache and cost constraints. No vendor selected. |

## 5. Evaluate engineering as one department

| Reading | Principle | Project decision |
| --- | --- | --- |
| [Cursor · Secure codebase indexing](https://cursor.com/es/blog/secure-codebase-indexing) | Reuse identical versioned content only within a trusted scope. | The optional developer index verifies Git revision, file digest and parser identity. There is no shared cross-company cache. |
| [Grab · Replaying merged changes](https://engineering.grab.com/replaying-merged-changes-knowledge-base-coding-agents-better) | Evaluate coding knowledge on pre-change snapshots with hidden outcomes. | The separate coding benchmark measures completed patches. It provides no evidence of employee question-answering quality. |
| [infra-lens · Repository tools](https://github.com/th3nolo/infra-lens) | Use an inspectable repository graph as one specialist source. | Offline Studio and contract lookup are developer utilities. Admission to an employee-facing space requires explicit publication of reviewed material. |

## Recommended order after this release

1. Pilot two teams with a real source of record, a named steward, one recurring decision and one support workflow each. Measure how often a person can resolve the question from the cited source. Capture corrections with consent.
2. Extend the opt-in folder and public GitHub adapters with upstream access synchronization, retries, deletion reconciliation and freshness monitoring. Do not mirror a source into a broader audience. Add identity federation before a wider rollout.
3. Add permission-aware research threads. Store references to evidence, recheck every source on every turn and share, and return a visible knowledge gap when access changes. Expose a client workflow for escalating missing answers to the steward.
4. Repeat the lexical, semantic and combined benchmark on held-out employee questions with the same source permissions and independent labels. Select infrastructure from measured quality, latency, operability and cost. Require a separate authorization and human confirmation design for any future action that changes external systems.

This is an engineering synthesis of public sources. The comparison article comes from a vendor. The Ramp page exposed its title and indexed excerpts during review. The design decisions and ordering above are specific to this project.
