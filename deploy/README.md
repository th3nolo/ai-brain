# Linux operations

## Trust boundaries

Use one firm per service account, database and gateway. The packaged systemd service binds only to `/run/wallcheck/api.sock` with mode 0660. Its runtime directory is 0750. The service UID owns private state in `/var/lib/wallcheck` with mode 0700. Only selected gateway processes should be members of `wallcheck-api`. Keep the service UID and its management CLI reserved for operators.

The gateway must authenticate remote clients, use TLS, map identities to individual Wallcheck tokens, limit traffic and redact secrets. Do not expose loopback development mode on shared hosts. Never place credentials or sensitive questions in URLs, command arguments, shell tracing or logs. Review the [security checklist](../SECURITY.md) before introducing client records.

## Upgrading existing instances

Company Brain 0.13.0 uses schema v12. The existing wallcheck service account, unit and database path are unchanged. Back up the database before upgrading. The developer commands do not require access to service state.

1. Stop traffic and the old service. Verify your recovery copy before opening the database with the new release. Review any existing custom systemd overrides and switch clients to the Unix socket.
2. Check all parent directories are trusted. The state directory must be owned by the service user with mode 0700. Existing database, WAL, shared memory and journal files must be regular files with one link, owned by that user with mode 0600. Never discard sidecars during an upgrade.
3. The first database command upgrades v1 through v11 to v12 atomically. Version 1 also receives the analytics tables with no grants. **Tokens from v1 and v2 expire 24 hours after migration.** Existing v3 token deadlines stay unchanged. Rotate and distribute new tokens through a secret manager within that window. Restarting does not reset it.
4. When crossing v3, incoming direct shares, team memberships and analytics grants for disabled users are removed. Exclusions, ownership, outgoing shares, team definitions in reports, history and administrative roles remain. Review permissions before re-enabling anyone.
5. Version 4 derives the UTC calendar from existing work entries and recovers the latest dataset reviewer from audit history where available. Existing reports retain version 1 metric semantics and advisory quality status. New calendar fields require explicit approval and new grants. No imported work is assumed reconciled. Plan a maintenance window and storage space for calendar and index construction.
6. Version 5 starts with no approved guidance. Review [domain examples](../CONTEXT.md) before using new phrasing or the optional planner. Built-in questions keep working. Check high-volume reports against the 50,000-fact limit before reopening the gateway. Review each active domain within 90 days and after a relevant definition or approval change.
7. Versions 6 through 10 add private memory, reviewed shared plans, confirmation feedback, voluntary contributions and impact assessment. Version 11 adds indexes and initializes a new generation per grant. Reissue pending suggestions after the upgrade. Confirm your [retention policy](../KNOWLEDGE.md#forget-private-mappings) and decide which local accounts may run the optional socket client. The adapter stays outside the service unit.
8. Version 12 creates empty knowledge spaces, sources, passage indexes and reviewed answer storage. No existing content is copied.
9. Old binaries reject schema v12. Roll back by stopping the service and restoring the verified pre-upgrade snapshot into a fresh private directory. Reconcile changes since that snapshot before admitting traffic.

## Installation

Use a Linux host with systemd, glibc compatible with the build host and the matching CPU architecture. Build from source with `make package` or obtain a trusted archive and digest. Compare the checksum against a digest from a trusted channel before executing code. Extract as an unprivileged user in a fresh private directory. The example uses x86-64.

```sh
sha256sum -c company-brain-0.13.0-linux-amd64.tar.gz.sha256
tar -xzf company-brain-0.13.0-linux-amd64.tar.gz
cd company-brain-0.13.0-linux-amd64
sha256sum -c MANIFEST.sha256
./company-brain version
```

Run these commands with installation privileges after checking the extracted files. The installer verifies the manifest and installs the binary, service, sysusers configuration and documentation. It never starts the service. Check that any existing account or group bearing these names belongs to this installation.

```sh
./install.sh
systemd-sysusers /etc/sysusers.d/wallcheck.conf
systemd-analyze verify /etc/systemd/system/wallcheck.service
systemctl daemon-reload
systemctl enable --now wallcheck
curl -q --noproxy '*' --unix-socket /run/wallcheck/api.sock -fsS http://localhost/healthz
```

For staging, set `DESTDIR` to an empty absolute directory before running the installer as an unprivileged user. The unit relies on [systemd directory and isolation controls](https://www.freedesktop.org/software/systemd/man/latest/systemd.exec.html). It denies IP networking and uses only filesystem Unix sockets. The optional model client runs separately.

## Provisioning

Run the CLI as the service identity. Each issuing command prints one token to stdout. Send it to an approved secret store. The lifetime defaults to 24 hours and accepts whole seconds from one minute to 720 hours. Rotation invalidates the previous credential immediately. It preserves existing grants and their original expiry.

```sh
operator() {
  runuser -u wallcheck -- /usr/local/bin/wallcheck -db /var/lib/wallcheck/wallcheck.db "$@"
}
admin_key=$(operator -ttl 8h add-admin policy policy@firm.example)
maya_key=$(operator add maya maya@firm.example)
operator team deal maya
maya_key=$(operator rotate maya)
operator disable maya
# Only after reviewing the identity, its walls and outstanding permissions
maya_key=$(operator enable maya)
```

Disabling drops incoming grants and team membership. Recreate required shares and grants explicitly. Ownership and administrator status survive. An expired token can be rotated. Only `enable` reactivates a disabled identity. A team command replaces up to 2,000 members atomically. Empty teams keep existing team shares and reports. Never recycle a team ID for another group.

Use the [README](../README.md#run-the-service) and [analytics examples](../ANALYTICS.md#run-it) with the following client wrapper in a shell that has socket access. The examples assume fresh accounts and a populated team.

```sh
api() {
  printf 'Authorization: Bearer %s\n' "$1" |
    curl -q --noproxy '*' --unix-socket /run/wallcheck/api.sock -fsS \
      -H @- -H 'Content-Type: application/json' -X "$2" \
      "http://localhost/v1/$3" --data-binary "${4-}"
}
api "$admin_key" GET audit
# After dataset review and grant
printf '%s\n' "$maya_key" | wallcheck -socket /run/wallcheck/api.sock ask 'Total minutes by matter?'
```

## Analytics operations

Assign accountable reviewers to each dataset. Approval sets the steward to the reviewer ID and invalidates existing grants. Check that names, business definitions and calendar conventions match the organization. Reconcile imported records with independent source totals every day. A check older than 24 hours cannot support a strict worklog report. See the [analytics guide](../ANALYTICS.md#reconcile-a-closed-period).

Review the admin quality summary, domain signals, daily outcomes and [CI scorecard](../CONTEXT.md#reading-the-scorecard) weekly. For a disputed metric, obtain a sanitized example, add a fixed test, review the business definition, update both guidance files as needed and bump the metric version for a change in meaning. Recreate affected pinned reports after sign-off. Keep approval for leadership or regulated decisions with an accountable human.

## Recovery and limits

1. Stop writes. Use SQLite's backup command under the service identity in a private directory with `umask 077`. For example, run `sqlite3 wallcheck.db ".backup 'snapshot.db'"`. Store backups on encrypted media. Never copy the live main file alone.
2. Verify `sqlite3 snapshot.db 'PRAGMA integrity_check; PRAGMA foreign_key_check;'` returns only `ok`. Rehearse restoration into a fresh 0700 directory with the database at 0600. Test with a separate private socket.
3. A stale backup can restore access. Reconcile policies, identities, token deadlines, team membership, grants and reports against authoritative records. Verify known allowed and denied reads on both APIs.
4. Monitor disk usage, audit export lag, response latency, memory pressure, policy age and 401, 403 and 503 rates at the gateway. The service limits concurrent API operations to 32 and serializes database transactions. Size the unit and proxy limits against measured demand. Loss of audit write capacity stops protected content delivery.
