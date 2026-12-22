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
