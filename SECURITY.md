# AI Brain security review

## Decision for 0.14.0

Use the package for staging on a dedicated Linux host. Production approval depends on the environment and the data owner. This repository review covers the Go API, SQLite policies, migrations, CLI, optional planner boundary, build inputs and service unit. It uses local fixtures and dependency checks. It does not certify a deployment, provide an independent penetration test or establish regulatory compliance.

One tenant owns one OS identity and one private database. The service trusts its host, operator, clock, policy authority and declared sources. A process running as the service UID can manage identities and read the database. A process with only socket access still needs its own bearer token.

For optional analytics, reader assessments are voluntary. [Learning impact reports](ANALYTICS.md#measuring-collective-learning-accuracy) require the active dataset steward and omit windows with fewer than three eligible readers. The database links verdicts to audit events, so operators with direct database access can associate them with accounts. Protect snapshots accordingly. No report can withdraw guidance.

## Team knowledge

Follow a [support question](GUIDE.md) through publication, retrieval and correction. A steward can publish the policy only if the entire team may read it. A proposal must cite an active passage. A second person checks the answer before publication. If a team member leaves or a source changes, verify that a fresh read cannot return stale guidance.

A space has a fixed team. Only current team members can read its content. Administrative privileges do not confer membership. A steward publishes complete source revisions and reviews answers. The server cannot verify upstream permissions or the truth of a human assertion. Treat each space as a single trust boundary, give it a dedicated team and synchronize revocation before new content. Do not copy materials with narrower access into the space. There is no automatic bridge from the restricted-resource subsystem.

The local model option discloses the question and authorized excerpts to a separate local service. MCP discloses the response to its host. Both must be trusted recipients. Rechecking after inference cannot recall content already released. Disable external forwarding, account for retention by the model service, isolate credentials and treat source content as untrusted. Expired sources stop being returned but bytes remain until replacement or withdrawal. The deletion watermark, audit, database pages and backups need a separate retention policy.

## Optional imports and models

[Connector setup](MULTILINGUAL.md#connect-a-source) requires a steward token on standard input and an explicit manifest. Treat that manifest, socket and directory ancestors as trusted operator configuration. Run folder jobs under a dedicated identity with read access to approved exports only. Disable network egress for those jobs and the embedding process. The optional public GitHub reader discloses the requested repository, path, revision and client network address to GitHub. It uses no GitHub credentials. Keep public and private jobs separate.

The embedding worker receives questions and source text over a private Unix socket. It verifies pinned file hashes and uses a local CPU runtime. Treat its Python environment as trusted code, pin and audit your deployment dependencies, and protect vectors and source fingerprints like the original documents. A failed sync leaves the last revision available until withdrawal or expiry. Monitor jobs and withdraw immediately on permission loss. The sample service starts without the worker or any sync jobs.

## Findings and controls

| Area | Current control | Verification |
| --- | --- | --- |
| Unbounded credentials | 24-hour default and migration window, explicit lifetime limits, expiry checked during authentication and before committing successful requests | Expiry, rotation, migration and restart tests |
| Disabled accounts | Disabling clears incoming direct shares, team memberships and dataset grants atomically. Rotation cannot enable a disabled identity. Wall exclusions stay in place. | Disable, re-enable, disabled recipient and blocked matter tests |
| Document access history | Successful protected reads and authenticated handler rejections now produce audit events. A failed audit write stops content delivery. A savepoint separates denial logging from failed mutations. | Read history, rollback, redaction and simulated audit outage |
| Storage isolation | Require a service-owned 0700 directory and private single-link database and sidecars. Check for enforcement objects at startup. Disable extension loading in release builds and set [trusted_schema](https://www.sqlite.org/pragma.html#pragma_trusted_schema) off per connection. | File modes, hard links, sidecars, SQLite settings and missing trigger tests |
| Local API access | The packaged service accepts Unix socket traffic only. The client group has socket access and no access to the state directory. The unit caps memory, tasks and file descriptors. | Unit verification, account dry run and installed socket workflow |
| Request ambiguity | Reject duplicate authorization and content type headers, unsupported encodings, unrecognized or duplicate parameters, non-ASCII field names and unexpected read/delete bodies. Bound audit pages and planner responses. | Strict request and model tests |
| Release integrity | Pin the SQLite driver, build a position-independent executable with immediate binding, RELRO and a non-executable stack. Ship an explicit file list, build metadata, dependency notices and SHA-256 checksums. | Package checks, staging install and [Go vulnerability checks](https://go.dev/doc/security/vuln/) on source and binary |

## Analytics assurance

The metric compiler consumes typed fields and fixed expressions. Facts, quality and reports always use the viewer's current access. A check reconciles counts and summed minutes for one resource against owner-supplied controls. Matched totals cannot detect offsetting mistakes, fraudulent input, an omitted resource or incorrect matter assignment. Checks do not authorize access. Review the steward, approved fields, declared sources and trustworthiness of the ingestion identity before relying on a result.

Query IDs are random references. Only the original caller can record a correction, once per query. Feedback uses a fixed reason and can include a replacement constrained query for a personal plan. See [memory controls](ANALYTICS.md#personal-query-memory) for the v6 retention and database trust boundary. The administrative summary excludes user IDs, prompts and values. Administrators still have access to the separate audit history. Saved reports retain the selected metric version and fail closed on a version mismatch.

The [reviewed context layer](CONTEXT.md) requires a current dataset grant and steward approval for the example and model paths. A revision is a change detector. The server always rechecks permissions and derives its own plan. Approved guidance cannot prove that an interpretation is correct. Keep questions free of client secrets and use only a trusted local runtime. Users with a dataset grant can still write constrained queries independently of guidance. Preview and execution both limit authorized input facts to 50,000. Monitor broader scan costs separately.

## Analytics retrieval and local agent clients

Access checks run before candidate ranking. Selection IDs bind the caller, grant generation, wording, source and review. The server checks authorization again at use. Renewed grants invalidate previous selections. The [local MCP adapter](KNOWLEDGE.md#local-agent-access) offers evidence and a preview with restricted fields. Its token file grants the capabilities of the underlying account to any process that can read it. Run the client as a separate user with a dedicated least-privilege credential and trusted client configuration. Keep the service account, socket owner and deployment paths under operator control. Treat questions, approved plan metadata, responses and audit exports as confidential.

## Source analysis

Use [map and replay](ENGINEERING.md) only in trusted checkouts as an unprivileged developer. Neither command opens application state. The exported graph and the replay report are source artifacts. Limit distribution to the people authorized to read that repository. Do not place customer data in case prompts, code identifiers or route names. Use the optional model only with a trusted isolated runtime. The systemd service offers no graph, Git or replay endpoints. CI builds Studio with a pinned external source tree. The standalone HTML stays out of the service installation.

## What was checked

- **Employee answers.** [Lifecycle tests](brain_test.go) exercise review, conflicting advice, changed sources, loss of access during inference and the read-only MCP tool. The [six team examples](brain_walkthrough_test.go) check the API against the fictional browser content. The company scorecard groups retrieval, abstention, access and review checks. These fixtures do not establish answer quality on enterprise data.
- **Policy enforcement.** The SQL matrix checks 1,152 combinations of grants, membership, wall modes, administrative status and detachment. Integration tests cover project restrictions, retrieval, concurrent policy updates and source history.
- **Analytics.** Tests cover per-viewer report execution, field approval, grant expiry, redaction before grouping, idempotent work events and deterministic query validation. The optional model transport uses simulated replies. Review any real model and its network policy separately.
- **Operations.** Tests upgrade v1, v2 and v3 fixtures, reopen the database, verify a restored snapshot and check that revoked access stays revoked. The package runs one scenario on loopback and again over a Unix socket from a clean staged install.
- **Dependencies.** Use a patched Go release and C toolchain. Go's database covers published Go advisories. Track the [embedded SQLite releases](https://sqlite.org/changes.html), host libc, kernel and systemd separately. Checksums detect a change relative to a trusted digest. They do not authenticate the publisher.

To repeat the checks on Linux with Go 1.27.5 or a newer patched toolchain, install the pinned checker into a directory on your PATH.

```sh
go install golang.org/x/vuln/cmd/govulncheck@v1.11.0
make package
make security
make simulator
```

## Before accepting real records

1. Name a steward for each team space and verify membership against the upstream source. Test a withdrawal, a reader losing access and a source revision before accepting a new feed. Measure how long a permissions change takes to reach AI Brain. Complete the [upgrade and installation checklist](deploy/README.md). Verify the socket, state permissions, backup restores and service restart under the actual host security policies.
2. Enforce per-client rate and connection limits at the gateway. For remote access require authenticated TLS there, preserve one authorization header, disable response caching and redact request bodies, search strings and credentials. Use a separate identity for each end user. Review [OWASP REST guidance](https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html).
3. Protect the database and backups with volume encryption. Export the audit stream to an independently controlled store. Establish retention, disk quotas, alerts for failed requests and audit delivery, and a recovery plan. The local log can be changed by the database operator. Account provisioning in older versions may have recorded email addresses.
4. Verify ownership and every incoming and outgoing grant when changing personnel. Disabling a user leaves owned resources, existing outgoing shares, reports and wall records intact. The operator can change policy indirectly by managing administrator identities. Use separate privileged accounts and monitor their activity.
5. Define a maximum age for policy data, monitor updates and block traffic at the gateway when that limit is exceeded. The last accepted wall remains effective until replaced. Ensure input provenance is complete. A user who can read material can copy it outside this service.
6. Benchmark the intended dataset, concurrency, account turnover and audit volume. Set capacity and recovery targets. The single SQLite writer serializes operations and there is no replicated failover. Aggregate results can identify small groups.

## Reporting and response

Report sensitive concerns privately to the repository owner using an agreed secure channel. Keep real documents, credentials and identifying details out of public issues. For a suspected credential disclosure, disable the identity, preserve the relevant events, review outgoing shares and provision fresh credentials only after the scope is understood.

## Developer test execution

Only the explicit local `knowledge.py check` command executes a test. It accepts a trusted index digest and full revision and resolves a content-bound ID to one named test with a fixed Node or Go argument list. The selected file comes from the pinned commit. The optional edit overlay reads existing tracked production paths from a trusted, stationary checkout. Changes to tests, new files and other files are outside its scope. A successful result covers only the selected test.

Tests can run arbitrary project code during discovery, compilation and setup. Use reviewed code and a dedicated low-privilege Linux account with trusted tools and module caches. Never run it as the service account or on untrusted pull requests. Bubblewrap isolates the network, clears the environment, omits history and private home files, and mounts a read-only source snapshot, system programs and the required Go build inputs. There is no fallback to direct execution. Timeouts and input limits do not bound total CPU, memory, process count or temporary storage. Use an isolated worker with resource limits for automation. The API and analyst never invoke this runner.
