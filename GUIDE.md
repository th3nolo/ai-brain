# AI Brain for teams

Use AI Brain when the answer lives in a document, a ticket, a conversation or a decision someone else remembers. [Explore the examples](https://th3nolo.github.io/ai-brain/) with fictional data. For your own sources, use the [research API, command line or an authorized assistant](BRAIN.md). The public site has no connection to your organization.

## Start with a decision

| Team | Question | Check before acting |
| --- | --- | --- |
| Support | How long is the Nimbus refund window? | Does the published policy apply to this purchase? A discussion about a future change can be misleading. |
| Finance | When is invoice reconciliation due? | Confirm the closing period and count business days according to the current checklist. |
| HR | Where do new hires book orientation? | Check whether the latest onboarding instructions still point to the same form. |
| Procurement | Who approves vendor renewals? | Distinguish the person who confirms funds from the person who signs off. |
| Operations | Who approves an Atlas rollback? | Confirm who can authorize the operation before anyone carries it out. |
| Engineering | Why did Atlas switch to durable queues? | Compare the decision record with the incident review. Ask the author if the accounts differ. |

## Read the evidence

Suppose a customer asks for a refund 20 days after purchase. Search for “How long is the Nimbus refund window?” Include the product name. Narrow the search to Support if the same term appears in several teams.

1. **Check the passage.** Open the cited source and verify the revision, date and exceptions. The time AI Brain received a document can differ from the date the policy took effect.
2. **Look for a reviewer.** A reviewed answer names the person who checked it. A matching excerpt is a lead. An assistant may highlight a passage without establishing that it applies to this customer.
3. **Handle uncertainty.** If the policy says 14 days and another reviewed source says 30, ask the responsible team which rule applies. A search with no evidence means there is nothing available to cite for this reader. Give the steward a specific question and the context needed to answer it.
4. **Share carefully.** Ask a colleague to run the same question using their own account. They may have access to different sources. Avoid copying excerpts to a wider channel.

AI Brain detects differences between approved answers to the same question. It cannot infer every disagreement buried in unreviewed documents. A human still decides whether to issue the refund.

## Ask in another language

When the [local multilingual model](MULTILINGUAL.md) is enabled, ask in your own language. The cited passage keeps its original wording. On a keyword-only installation, shared words and names matter more.

A Spanish-speaking teammate asks “¿Qué plazo tengo para pedir un reembolso de Nimbus?” The product name can help find the English refund policy. If the question is about invoice reconciliation, English text may share no useful words with a Spanish question. Even when a name matches, the wrong document can rank first. For example, two teams use the name Atlas for different decisions.

Review recurring questions in the wording people use. A teammate can propose the Spanish question with an answer supported by the original passage. A steward who understands both languages should check the meaning, audience and effective date. AI Brain preserves the approved text. It has no built-in translation step. A source revision invalidates every answer linked to that revision.

### Check what a pilot measures

The [question exercise](https://github.com/th3nolo/ai-brain/blob/main/test/question_check.py) runs the actual service on a private socket using six fictional English documents. The keyword baseline starts with one approved question per team. The model comparison also tests all questions before any approvals. It asks those six questions, six English paraphrases and six Spanish variants across all spaces. Look at three outcomes separately.

- **Intended passage first.** Can the reader find the right passage without sorting through unrelated results?
- **Intended passage anywhere.** Is the right passage among the results, even if another source ranks higher?
- **Reviewed answer.** Has the steward approved this wording and is the cited revision still current?

Then the exercise submits and approves each additional wording with the same English answer, checks a reader outside all spaces and withdraws the sources. These steps simulate review to test the API. They cannot judge the quality of a translation or the time a person saves.

Run from a source checkout on Linux with Python 3.10 or later after `make build`.

```sh
python3 test/question_check.py ./ai-brain > questions.json
jq '.summary' questions.json
```

Ten local runs of version 0.13.0 with the same six documents produced the following counts per run before approving additional wording. Each run uses the same questions. Tied results can change order.

| Questions | Intended passage first | Intended passage anywhere | Reviewed answer |
| --- | --- | --- | --- |
| Original English | 6 of 6 | 6 of 6 | 6 of 6 |
| English paraphrase | 5 of 6 | 5 of 6 | 0 of 6 |
| Spanish | 2 of 6 | 3 of 6 | 0 of 6 |

For the Spanish question about durable queues, a passage about Atlas rollbacks ranked above the migration decision. Both documents mention Atlas. The reader still needed to check which passage supported the decision.

After explicit approval, all 18 questions returned the corresponding reviewed English answer. A reader outside the spaces saw no passages. With all sources withdrawn, no answers or passages remained available. Measure your own questions separately. These baseline counts use keyword search and synthetic reviews. In the [local model comparison](MULTILINGUAL.md#what-changed), Spanish retrieval rose to 5 of 6 first and 6 of 6 in the top five. The same Atlas mix-up survived both multilingual search and a second model selecting passages.

## Turn a correction into team knowledge

**Reader.** Propose one concise answer tied to a specific passage. Include only facts everyone in the space may read. Keep customer identifiers out of reusable guidance.

**Steward.** Inspect the source and check its scope. Approve a supported answer from a teammate, or retire an inaccurate one. For a policy change, publish the new source revision first. Answers linked to the old revision disappear. A teammate can then propose a replacement for fresh review.

**Operator.** Keep membership and sources synchronized with their owners. Each space has one audience. If a document becomes more restricted, withdraw it or remove access before publishing changes. Verify access again after a restore. See [operating a team space](deploy/README.md#provisioning).

## Choose the right tool

- **What does our policy say?** Use [company research](BRAIN.md#research-contract) for sources and reviewed answers. The read-only assistant tool is `company_research`. Proposals and reviews use the authenticated API.
- **How many minutes did we record?** Use [analytics](ANALYTICS.md) for calculations over approved inventory and work records. A document about a metric can explain its definition. The live value requires a dataset and a current grant.
- **Can I share this restricted file?** Check [record permissions](RESTRICTED.md). Access to a file never publishes it to a team space.
- **Where is the research endpoint implemented?** The optional [developer guide](ENGINEERING.md) covers source inspection. Employee research never executes repository code.

## Run a useful pilot

Choose a recurring question with a named source owner. Have the owner record the expected answer, source revision, passage and allowed audience before testing. Include a question that needs clarification and one with no answer. Exercise a correction, a source update and an access change.

Record how often a reader can make the right decision using the cited source, how often they must ask for help, and how long a correction takes to reach the next reader. Log the outcome without storing unnecessary personal details. Review wrong answers and missing sources with the owner. Investigate any unauthorized disclosure immediately. [Evaluation design](RESEARCH.md) explains which checks are automated and which still require people.
