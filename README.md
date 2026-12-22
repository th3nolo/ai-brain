# Wallcheck

[**Open the interactive demo**](https://th3nolo.github.io/ethical-walls-poc/) · [Policy engine](docs/engine.js) · [Tests](test/)

Can a lawyer read a shared AI summary after the source file they were barred from seeing has been removed? Try it with two fictional matters and four people.

**Credit** — This independent proof of concept is inspired by Harvey’s [*Building Ethical Wall Enforcement Into Harvey*](https://www.harvey.ai/blog/building-ethical-wall-enforcement-into-harvey) by Shuaiwei Cui, Lilly Xia, and Nick Howlett (November 13, 2026). All code, examples, and artwork here are original. Harvey is unaffiliated with this project.

## Try it in a minute

1. As **Maya**, remove **Merger precedent** from the deal summary. The answer still compares two review periods, so the Redwood check stays in the decision trace.
2. Select **Leo** under **Acting as**. He has the deal team’s shared link. Redwood blocks him, so the conversation returns a 404.
3. Switch to **Deal room**. In the filtered view Leo sees only the term sheet. Switch to the restricted view and the entire project disappears from his preview.
4. **Reset demo**, then **Share** with **Nora**. The simulator switches to her view. In **Edit walls**, add Nora to Redwood’s block list and sync. The same conversation is now unavailable to her.

Check **Simulate a provider outage** before syncing to see the previous policy stay in effect. Loading any example restores the original data.

## What the engine checks

A read needs ordinary permission **and** clearance for every matter attached to the work. The starting conversation combines Northstar’s allow list with Redwood’s block list.

| Reader | Conversation permission | Northstar | Redwood | Result |
| --- | --- | --- | --- | --- |
| Maya | Owner | Pass | Pass | 200 |
| Leo | Deal team | Pass | Blocked | 404 |
| Nora | None | Pass | Pass | 404 |
| Owen | Deal team | Blocked | Pass | 404 |

- **Policy sync** imports matter metadata separately. A missing policy denies access. A failed fetch or incomplete block list preserves the last policy. Unmatched people stay off allow lists.
- **Matter search** checks current clearance before showing results. Owen can list all matters as a wall admin. Opening the work still requires clearance.
- **Conversations** keep a history of source matters. Attaching a project adds every file’s matter, including uncited files.
- **Retrieval** filters before ranking and rechecks current grants and walls before returning text. Search for `review` as Maya and Leo to compare their model inputs.
- **Sharing** checks a direct recipient immediately. Group links and direct shares both require fresh checks on every read.

## Run locally

Use Node.js 22 or newer. No dependencies, API keys, or build step are required.

```sh
git clone https://github.com/th3nolo/ethical-walls-poc.git
cd ethical-walls-poc
npm test
npm start
```

Open [localhost on port 3000](http://127.0.0.1:3000/). The browser simulator and the local HTTP API use the same engine with **separate in-memory copies** of the fixtures. Changes in one stay in that copy. Reload the page or restart the server to reset the respective copy.

### Compare the API responses

```sh
base=http://127.0.0.1:3000/api
curl -i -H 'X-Demo-User: maya' "$base/resources/summary"  # 200
curl -i -H 'X-Demo-User: leo'  "$base/resources/summary"  # 404
curl -i -H 'X-Demo-User: leo'  "$base/resources/unknown"  # same 404
curl -H 'X-Demo-User: leo' "$base/matters?q=Redwood"      # []
curl -H 'X-Demo-User: leo' "$base/retrieve?q=review"     # term sheet only
curl -i -X POST -H 'X-Demo-User: maya' "$base/summary/share/nora"
curl -i -H 'X-Demo-User: nora' "$base/resources/summary" # 200 after the share
```

## Scope

This is a teaching tool. **Use fictional data only.** GitHub Pages serves the static simulator, which intentionally exposes all fixtures and policy decisions. The local [HTTP API](server.js) omits diagnostic traces and returns the same status and body for unknown and denied resources. Its identity header is caller-controlled for testing. Anyone can impersonate any demo user.

The example uses one workspace, a mock policy provider, in-memory search, and a fixed answer. It does not contact a model or implement authentication, durable jobs, persistent audit storage, or a production security boundary.
